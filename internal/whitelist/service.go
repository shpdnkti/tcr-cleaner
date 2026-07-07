package whitelist

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/shpdnkti/tcr-cleaner/internal/artifact"
	"github.com/shpdnkti/tcr-cleaner/internal/config"
	"github.com/shpdnkti/tcr-cleaner/internal/model"
)

type SourcePresenceChecker interface {
	Exists(ctx context.Context, identity model.SourceIdentity) (bool, error)
}

type AddRequest struct {
	Source    string
	Commit    string
	Operator  string
	Reason    string
	TicketURL string
	Entries   []EntryRequest
}

type EntryRequest struct {
	SourceNamespace  string `json:"source_namespace"`
	SourceRepository string `json:"source_repository"`
	ChartName        string `json:"chart_name"`
	ChartVersion     string `json:"chart_version"`
	AllowAbsent      bool   `json:"allow_absent"`
	Reason           string `json:"reason"`
	TicketURL        string `json:"ticket_url"`
}

type Result struct {
	SchemaVersion int             `json:"schema_version"`
	Environment   string          `json:"environment"`
	Source        string          `json:"source"`
	UpdatedAt     string          `json:"updated_at"`
	HistoryKey    string          `json:"history_key"`
	Added         []ResultEntry   `json:"added"`
	Existing      []ResultEntry   `json:"existing"`
	Failed        []ResultEntry   `json:"failed"`
	Warnings      []ResultWarning `json:"warnings"`
}

type ResultEntry struct {
	model.SourceIdentity
	Status string `json:"status"`
}

type ResultWarning struct {
	Code string `json:"code"`
	model.SourceIdentity
}

type batchEntriesFile struct {
	EntriesSchemaVersion int            `json:"entries_schema_version"`
	Entries              []EntryRequest `json:"entries"`
}

func ParseBatchEntries(data []byte) ([]EntryRequest, error) {
	var file batchEntriesFile
	if err := json.Unmarshal(data, &file); err != nil {
		return nil, err
	}
	if file.EntriesSchemaVersion != 1 {
		return nil, fmt.Errorf("entries_schema_version must be 1")
	}
	return file.Entries, nil
}

func Add(ctx context.Context, cfg config.Config, store artifact.Store, checker SourcePresenceChecker, request AddRequest) (Result, error) {
	return addWithNow(ctx, cfg, store, checker, request, time.Now)
}

func addWithNow(ctx context.Context, cfg config.Config, store artifact.Store, checker SourcePresenceChecker, request AddRequest, now func() time.Time) (Result, error) {
	if request.Source == "" {
		return Result{}, fmt.Errorf("source is required")
	}
	if len(request.Entries) == 0 {
		return Result{}, fmt.Errorf("at least one entry is required")
	}
	for _, entry := range request.Entries {
		if err := validateEntry(cfg, request, entry); err != nil {
			return Result{}, err
		}
	}
	for _, entry := range request.Entries {
		identity := buildIdentity(cfg, entry)
		if request.Source == "manual-backfill" && entry.AllowAbsent {
			continue
		}
		exists, err := checker.Exists(ctx, identity)
		if err != nil {
			return Result{}, fmt.Errorf("check source chart version %s: %w", identity.Key(), err)
		}
		if !exists {
			return Result{}, fmt.Errorf("source chart version not found: %s", identity.Key())
		}
	}

	current, err := store.GetLatest(ctx)
	if err != nil {
		return Result{}, err
	}
	if current.SchemaVersion != 0 && current.SchemaVersion != 1 {
		return Result{}, fmt.Errorf("unsupported whitelist schema version %d", current.SchemaVersion)
	}
	if current.Environment != "" && current.Environment != cfg.Environment {
		return Result{}, fmt.Errorf("whitelist environment %q does not match config environment %q", current.Environment, cfg.Environment)
	}

	updatedAt := now().Format(time.RFC3339)
	merged := model.Whitelist{
		SchemaVersion: 1,
		Environment:   cfg.Environment,
		UpdatedAt:     updatedAt,
	}

	existingByKey := map[string]model.WhitelistEntry{}
	for _, entry := range current.Entries {
		existingByKey[entry.Key()] = entry
	}

	result := Result{
		SchemaVersion: 1,
		Environment:   cfg.Environment,
		Source:        request.Source,
		UpdatedAt:     updatedAt,
	}
	requestedIDs := make([]model.SourceIdentity, 0, len(request.Entries))

	for _, entry := range request.Entries {
		identity := buildIdentity(cfg, entry)
		requestedIDs = append(requestedIDs, identity)

		mergedEntry, warning := mergeEntry(existingByKey[identity.Key()], identity, request, entry, updatedAt)
		existingByKey[identity.Key()] = mergedEntry

		if mergedEntry.ReleasedAt == "" {
			mergedEntry.ReleasedAt = updatedAt
			existingByKey[identity.Key()] = mergedEntry
		}

		if _, existed := existingEntry(current.Entries, identity.Key()); existed {
			result.Existing = append(result.Existing, ResultEntry{
				SourceIdentity: identity,
				Status:         "already_exists",
			})
			if warning {
				result.Warnings = append(result.Warnings, ResultWarning{
					Code:           "already_exists_conflict_ignored",
					SourceIdentity: identity,
				})
			}
			continue
		}

		result.Added = append(result.Added, ResultEntry{
			SourceIdentity: identity,
			Status:         "added",
		})
	}

	keys := make([]string, 0, len(existingByKey))
	for key := range existingByKey {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	merged.Entries = make([]model.WhitelistEntry, 0, len(keys))
	for _, key := range keys {
		merged.Entries = append(merged.Entries, existingByKey[key])
	}

	historyKey := buildHistoryKey(cfg.WhitelistStore.HistoryPrefix, now(), request, requestedIDs)
	result.HistoryKey = historyKey

	if err := store.PutHistory(ctx, historyKey, merged); err != nil {
		return Result{}, err
	}
	if err := store.PutLatest(ctx, merged); err != nil {
		return Result{}, err
	}
	if err := store.VerifyLatestContains(ctx, requestedIDs); err != nil {
		return Result{}, err
	}

	return result, nil
}

func validateEntry(cfg config.Config, request AddRequest, entry EntryRequest) error {
	if entry.SourceNamespace == "" || entry.SourceRepository == "" || entry.ChartName == "" || entry.ChartVersion == "" {
		return fmt.Errorf("source_namespace, source_repository, chart_name, and chart_version are required")
	}
	if !cfg.AllowsRepository(entry.SourceNamespace, entry.SourceRepository) {
		return fmt.Errorf("unknown source repository %s/%s", entry.SourceNamespace, entry.SourceRepository)
	}
	if entry.AllowAbsent && request.Source != "manual-backfill" {
		return fmt.Errorf("allow_absent is only supported for manual-backfill")
	}
	if entry.AllowAbsent {
		if request.Operator == "" {
			return fmt.Errorf("operator is required when allow_absent is true")
		}
		if firstNonEmpty(entry.Reason, request.Reason) == "" {
			return fmt.Errorf("reason is required when allow_absent is true")
		}
		if firstNonEmpty(entry.TicketURL, request.TicketURL) == "" {
			return fmt.Errorf("ticket_url is required when allow_absent is true")
		}
	}
	return nil
}

func buildIdentity(cfg config.Config, entry EntryRequest) model.SourceIdentity {
	return model.SourceIdentity{
		SourceInstanceID: cfg.Registry.SourceInstanceID,
		SourceNamespace:  entry.SourceNamespace,
		SourceRepository: entry.SourceRepository,
		ChartName:        entry.ChartName,
		ChartVersion:     entry.ChartVersion,
	}
}

func mergeEntry(existing model.WhitelistEntry, identity model.SourceIdentity, request AddRequest, entry EntryRequest, releasedAt string) (model.WhitelistEntry, bool) {
	if isZeroWhitelistEntry(existing) {
		return model.WhitelistEntry{
			SourceIdentity:                  identity,
			Source:                          request.Source,
			ReleasedAt:                      releasedAt,
			Commit:                          request.Commit,
			Operator:                        request.Operator,
			TicketURL:                       firstNonEmpty(entry.TicketURL, request.TicketURL),
			Reason:                          firstNonEmpty(entry.Reason, request.Reason),
			RegisteredWithoutSourcePresence: request.Source == "manual-backfill" && entry.AllowAbsent,
		}, false
	}

	conflict := false
	merged := existing
	merged.SourceIdentity = identity

	merged.Source, conflict = mergeStringField(merged.Source, request.Source, conflict)
	merged.Commit, conflict = mergeStringField(merged.Commit, request.Commit, conflict)
	merged.Operator, conflict = mergeStringField(merged.Operator, request.Operator, conflict)
	merged.TicketURL, conflict = mergeStringField(merged.TicketURL, firstNonEmpty(entry.TicketURL, request.TicketURL), conflict)
	merged.Reason, conflict = mergeStringField(merged.Reason, firstNonEmpty(entry.Reason, request.Reason), conflict)
	if merged.ReleasedAt == "" {
		merged.ReleasedAt = releasedAt
	}

	return merged, conflict
}

func isZeroWhitelistEntry(entry model.WhitelistEntry) bool {
	return entry.SourceInstanceID == "" &&
		entry.SourceNamespace == "" &&
		entry.SourceRepository == "" &&
		entry.ChartName == "" &&
		entry.ChartVersion == ""
}

func mergeStringField(existing, incoming string, conflict bool) (string, bool) {
	if existing == "" {
		return incoming, conflict
	}
	if incoming != "" && existing != incoming {
		return existing, true
	}
	return existing, conflict
}

func existingEntry(entries []model.WhitelistEntry, key string) (model.WhitelistEntry, bool) {
	for _, entry := range entries {
		if entry.Key() == key {
			return entry, true
		}
	}
	return model.WhitelistEntry{}, false
}

func buildHistoryKey(prefix string, now time.Time, request AddRequest, ids []model.SourceIdentity) string {
	timestamp := now.UTC().Format("20060102T150405.000000000Z")
	return strings.TrimRight(prefix, "/") + "/" + timestamp + "-" + historyRequestSuffix(request, ids) + ".json"
}

func historyRequestSuffix(request AddRequest, ids []model.SourceIdentity) string {
	keys := make([]string, 0, len(ids))
	for _, id := range ids {
		keys = append(keys, id.Key())
	}
	sort.Strings(keys)
	sum := sha256.Sum256([]byte(request.Source + "\n" + strings.Join(keys, "\n")))
	return fmt.Sprintf("%x", sum[:6])
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}
