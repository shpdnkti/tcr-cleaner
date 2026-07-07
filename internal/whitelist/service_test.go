package whitelist

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/shpdnkti/tcr-cleaner/internal/config"
	"github.com/shpdnkti/tcr-cleaner/internal/model"
)

func TestParseBatchEntriesRejectsMissingSchemaVersion(t *testing.T) {
	t.Parallel()

	_, err := ParseBatchEntries([]byte(`{
  "entries": [
    {
      "source_namespace": "blueking",
      "source_repository": "stable-charts",
      "chart_name": "bk-foo",
      "chart_version": "1.2.3"
    }
  ]
}`))
	if err == nil || !strings.Contains(err.Error(), "entries_schema_version must be 1") {
		t.Fatalf("expected schema version error, got %v", err)
	}
}

func TestAddRejectsUnknownRepository(t *testing.T) {
	t.Parallel()

	cfg := testConfig()
	store := &fakeStore{}
	checker := &fakePresenceChecker{}

	_, err := Add(context.Background(), cfg, store, checker, AddRequest{
		Source: "release-ci",
		Commit: "abc123",
		Entries: []EntryRequest{{
			SourceNamespace:  "blueking",
			SourceRepository: "unknown-charts",
			ChartName:        "bk-foo",
			ChartVersion:     "1.2.3",
		}},
	})
	if err == nil || !strings.Contains(err.Error(), "unknown source repository") {
		t.Fatalf("expected unknown repository error, got %v", err)
	}
	if len(store.calls) != 0 {
		t.Fatalf("store should not be touched, got calls %v", store.calls)
	}
}

func TestAddReleaseCIRequiresSourceChartExistence(t *testing.T) {
	t.Parallel()

	cfg := testConfig()
	store := &fakeStore{}
	checker := &fakePresenceChecker{
		existsByKey: map[string]bool{
			testIdentity().Key(): false,
		},
	}

	_, err := Add(context.Background(), cfg, store, checker, AddRequest{
		Source:  "release-ci",
		Commit:  "abc123",
		Entries: []EntryRequest{testEntryRequest()},
	})
	if err == nil || !strings.Contains(err.Error(), "source chart version not found") {
		t.Fatalf("expected missing source chart error, got %v", err)
	}
	if len(store.calls) != 0 {
		t.Fatalf("store should not be touched, got calls %v", store.calls)
	}
}

func TestAddRejectsAllowAbsentOutsideManualBackfill(t *testing.T) {
	t.Parallel()

	cfg := testConfig()
	store := &fakeStore{}
	checker := &fakePresenceChecker{}

	_, err := Add(context.Background(), cfg, store, checker, AddRequest{
		Source: "release-ci",
		Commit: "abc123",
		Entries: []EntryRequest{{
			SourceNamespace:  "blueking",
			SourceRepository: "stable-charts",
			ChartName:        "bk-foo",
			ChartVersion:     "1.2.3",
			AllowAbsent:      true,
		}},
	})
	if err == nil || !strings.Contains(err.Error(), "allow_absent is only supported for manual-backfill") {
		t.Fatalf("expected allow_absent validation error, got %v", err)
	}
	if len(store.calls) != 0 {
		t.Fatalf("store should not be touched, got calls %v", store.calls)
	}
	if got := len(checker.seen); got != 0 {
		t.Fatalf("source checks should not run, got %d", got)
	}
}

func TestAddManualBackfillAllowsAbsentOnlyWithAllowAbsent(t *testing.T) {
	t.Parallel()

	cfg := testConfig()
	identity := testIdentity()

	_, err := Add(context.Background(), cfg, &fakeStore{}, &fakePresenceChecker{
		existsByKey: map[string]bool{identity.Key(): false},
	}, AddRequest{
		Source:   "manual-backfill",
		Operator: "alice",
		Reason:   "historical external release",
		Entries:  []EntryRequest{testEntryRequest()},
	})
	if err == nil || !strings.Contains(err.Error(), "source chart version not found") {
		t.Fatalf("expected missing source chart error without allow_absent, got %v", err)
	}

	store := &fakeStore{}
	checker := &fakePresenceChecker{
		existsByKey: map[string]bool{identity.Key(): false},
	}
	result, err := Add(context.Background(), cfg, store, checker, AddRequest{
		Source:    "manual-backfill",
		Operator:  "alice",
		Reason:    "historical external release",
		TicketURL: "https://example.com/change/123",
		Entries: []EntryRequest{{
			SourceNamespace:  identity.SourceNamespace,
			SourceRepository: identity.SourceRepository,
			ChartName:        identity.ChartName,
			ChartVersion:     identity.ChartVersion,
			AllowAbsent:      true,
		}},
	})
	if err != nil {
		t.Fatalf("Add returned error: %v", err)
	}
	if got := len(checker.seen); got != 0 {
		t.Fatalf("allow_absent should skip source presence checks, got %d", got)
	}
	if got := len(result.Added); got != 1 {
		t.Fatalf("added count = %d, want 1", got)
	}
	if got := store.latestWritten.Entries[0].RegisteredWithoutSourcePresence; !got {
		t.Fatalf("RegisteredWithoutSourcePresence = %v, want true", got)
	}
}

func TestAddManualBackfillAllowAbsentRequiresAuditMetadata(t *testing.T) {
	t.Parallel()

	cfg := testConfig()
	identity := testIdentity()

	testCases := []struct {
		name    string
		request AddRequest
		wantErr string
	}{
		{
			name: "missing operator",
			request: AddRequest{
				Source:    "manual-backfill",
				Reason:    "historical external release",
				TicketURL: "https://example.com/change/123",
				Entries: []EntryRequest{{
					SourceNamespace:  identity.SourceNamespace,
					SourceRepository: identity.SourceRepository,
					ChartName:        identity.ChartName,
					ChartVersion:     identity.ChartVersion,
					AllowAbsent:      true,
				}},
			},
			wantErr: "operator is required when allow_absent is true",
		},
		{
			name: "missing reason",
			request: AddRequest{
				Source:    "manual-backfill",
				Operator:  "alice",
				TicketURL: "https://example.com/change/123",
				Entries: []EntryRequest{{
					SourceNamespace:  identity.SourceNamespace,
					SourceRepository: identity.SourceRepository,
					ChartName:        identity.ChartName,
					ChartVersion:     identity.ChartVersion,
					AllowAbsent:      true,
				}},
			},
			wantErr: "reason is required when allow_absent is true",
		},
		{
			name: "missing ticket",
			request: AddRequest{
				Source:   "manual-backfill",
				Operator: "alice",
				Reason:   "historical external release",
				Entries: []EntryRequest{{
					SourceNamespace:  identity.SourceNamespace,
					SourceRepository: identity.SourceRepository,
					ChartName:        identity.ChartName,
					ChartVersion:     identity.ChartVersion,
					AllowAbsent:      true,
				}},
			},
			wantErr: "ticket_url is required when allow_absent is true",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			store := &fakeStore{}
			checker := &fakePresenceChecker{}

			_, err := Add(context.Background(), cfg, store, checker, tc.request)
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("expected error containing %q, got %v", tc.wantErr, err)
			}
			if len(store.calls) != 0 {
				t.Fatalf("store should not be touched, got calls %v", store.calls)
			}
			if got := len(checker.seen); got != 0 {
				t.Fatalf("source checks should not run, got %d", got)
			}
		})
	}

	store := &fakeStore{}
	checker := &fakePresenceChecker{}
	_, err := Add(context.Background(), cfg, store, checker, AddRequest{
		Source:   "manual-backfill",
		Operator: "alice",
		Entries: []EntryRequest{{
			SourceNamespace:  identity.SourceNamespace,
			SourceRepository: identity.SourceRepository,
			ChartName:        identity.ChartName,
			ChartVersion:     identity.ChartVersion,
			AllowAbsent:      true,
			Reason:           "historical external release",
			TicketURL:        "https://example.com/change/123",
		}},
	})
	if err != nil {
		t.Fatalf("expected audit-complete manual backfill to succeed, got %v", err)
	}
	if got := len(checker.seen); got != 0 {
		t.Fatalf("allow_absent should skip source presence checks, got %d", got)
	}
}

func TestAddExistingAuditFieldConflictsProduceWarning(t *testing.T) {
	t.Parallel()

	cfg := testConfig()
	identity := testIdentity()
	store := &fakeStore{
		latest: model.Whitelist{
			SchemaVersion: 1,
			Environment:   cfg.Environment,
			UpdatedAt:     "2026-07-07T08:00:00+08:00",
			Entries: []model.WhitelistEntry{{
				SourceIdentity: identity,
				Source:         "release-ci",
				ReleasedAt:     "2026-07-07T08:00:00+08:00",
				Commit:         "old-commit",
				Operator:       "old-operator",
				Reason:         "old reason",
				TicketURL:      "https://example.com/old",
			}},
		},
	}
	checker := &fakePresenceChecker{
		existsByKey: map[string]bool{identity.Key(): true},
	}

	result, err := Add(context.Background(), cfg, store, checker, AddRequest{
		Source:    "release-ci",
		Commit:    "new-commit",
		Operator:  "new-operator",
		Reason:    "new reason",
		TicketURL: "https://example.com/new",
		Entries:   []EntryRequest{testEntryRequest()},
	})
	if err != nil {
		t.Fatalf("Add returned error: %v", err)
	}
	if got := len(result.Warnings); got == 0 {
		t.Fatalf("expected warning, got none")
	}
	if got, want := result.Warnings[0].Code, "already_exists_conflict_ignored"; got != want {
		t.Fatalf("warning code = %q, want %q", got, want)
	}
	entry := store.latestWritten.Entries[0]
	if entry.Commit != "old-commit" || entry.Operator != "old-operator" || entry.Reason != "old reason" || entry.TicketURL != "https://example.com/old" {
		t.Fatalf("existing audit fields should win, got %+v", entry)
	}
}

func TestAddResultUsesSchemaVersionOneAndPersistsInOrder(t *testing.T) {
	t.Parallel()

	cfg := testConfig()
	store := &fakeStore{}
	checker := &fakePresenceChecker{
		existsByKey: map[string]bool{testIdentity().Key(): true},
	}
	now := time.Date(2026, 7, 7, 10, 0, 0, 0, time.FixedZone("CST", 8*60*60))

	result, err := addWithNow(context.Background(), cfg, store, checker, AddRequest{
		Source:  "release-ci",
		Commit:  "abc123",
		Entries: []EntryRequest{testEntryRequest()},
	}, func() time.Time {
		return now
	})
	if err != nil {
		t.Fatalf("Add returned error: %v", err)
	}
	if got, want := result.SchemaVersion, 1; got != want {
		t.Fatalf("schema version = %d, want %d", got, want)
	}
	if got, want := store.calls, []string{"GetLatest", "PutHistory", "PutLatest", "VerifyLatestContains"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("store calls = %v, want %v", got, want)
	}
	if got := store.historyKey; !strings.HasPrefix(got, cfg.WhitelistStore.HistoryPrefix) {
		t.Fatalf("history key = %q, want prefix %q", got, cfg.WhitelistStore.HistoryPrefix)
	}
	if got, want := store.verifiedIDs, []model.SourceIdentity{testIdentity()}; !reflect.DeepEqual(got, want) {
		t.Fatalf("verified ids = %#v, want %#v", got, want)
	}
}

func TestAddHistoryKeyDoesNotCollideForDistinctRequestsInSameSecond(t *testing.T) {
	t.Parallel()

	cfg := testConfig()
	now := time.Date(2026, 7, 7, 10, 0, 0, 123456789, time.FixedZone("CST", 8*60*60))

	store1 := &fakeStore{}
	result1, err := addWithNow(context.Background(), cfg, store1, &fakePresenceChecker{
		existsByKey: map[string]bool{testIdentity().Key(): true},
	}, AddRequest{
		Source:  "release-ci",
		Commit:  "abc123",
		Entries: []EntryRequest{testEntryRequest()},
	}, func() time.Time {
		return now
	})
	if err != nil {
		t.Fatalf("first Add returned error: %v", err)
	}

	otherEntry := EntryRequest{
		SourceNamespace:  "blueking",
		SourceRepository: "preview-charts",
		ChartName:        "bk-bar",
		ChartVersion:     "2.0.0",
	}
	otherIdentity := model.SourceIdentity{
		SourceInstanceID: "tcr-abc123",
		SourceNamespace:  "blueking",
		SourceRepository: "preview-charts",
		ChartName:        "bk-bar",
		ChartVersion:     "2.0.0",
	}
	store2 := &fakeStore{}
	result2, err := addWithNow(context.Background(), cfg, store2, &fakePresenceChecker{
		existsByKey: map[string]bool{otherIdentity.Key(): true},
	}, AddRequest{
		Source:  "release-ci",
		Commit:  "abc123",
		Entries: []EntryRequest{otherEntry},
	}, func() time.Time {
		return now
	})
	if err != nil {
		t.Fatalf("second Add returned error: %v", err)
	}

	if result1.HistoryKey == result2.HistoryKey {
		t.Fatalf("history keys collided: %q", result1.HistoryKey)
	}
	wantPrefix := cfg.WhitelistStore.HistoryPrefix + "20260707T020000.123456789Z-"
	if !strings.HasPrefix(result1.HistoryKey, wantPrefix) || !strings.HasPrefix(result2.HistoryKey, wantPrefix) {
		t.Fatalf("history keys %q and %q should share UTC prefix %q", result1.HistoryKey, result2.HistoryKey, wantPrefix)
	}
}

func testConfig() config.Config {
	return config.Config{
		SchemaVersion: 1,
		Environment:   "tcr-abc123",
		Registry: config.Registry{
			SourceName:       "tcr-gz",
			SourceInstanceID: "tcr-abc123",
		},
		SourceRepositories: []config.SourceRepository{
			{SourceNamespace: "blueking", SourceRepository: "stable-charts"},
			{SourceNamespace: "blueking", SourceRepository: "preview-charts"},
		},
		WhitelistStore: config.WhitelistStore{
			HistoryPrefix: "whitelist/tcr-abc123/history/",
		},
	}
}

func testEntryRequest() EntryRequest {
	return EntryRequest{
		SourceNamespace:  "blueking",
		SourceRepository: "stable-charts",
		ChartName:        "bk-foo",
		ChartVersion:     "1.2.3",
	}
}

func testIdentity() model.SourceIdentity {
	return model.SourceIdentity{
		SourceInstanceID: "tcr-abc123",
		SourceNamespace:  "blueking",
		SourceRepository: "stable-charts",
		ChartName:        "bk-foo",
		ChartVersion:     "1.2.3",
	}
}

type fakeStore struct {
	latest         model.Whitelist
	calls          []string
	historyKey     string
	historyWritten model.Whitelist
	latestWritten  model.Whitelist
	verifiedIDs    []model.SourceIdentity
}

func (f *fakeStore) GetLatest(context.Context) (model.Whitelist, error) {
	f.calls = append(f.calls, "GetLatest")
	return f.latest, nil
}

func (f *fakeStore) PutHistory(_ context.Context, key string, whitelist model.Whitelist) error {
	f.calls = append(f.calls, "PutHistory")
	f.historyKey = key
	f.historyWritten = whitelist
	return nil
}

func (f *fakeStore) PutLatest(_ context.Context, whitelist model.Whitelist) error {
	f.calls = append(f.calls, "PutLatest")
	f.latestWritten = whitelist
	return nil
}

func (f *fakeStore) VerifyLatestContains(_ context.Context, ids []model.SourceIdentity) error {
	f.calls = append(f.calls, "VerifyLatestContains")
	f.verifiedIDs = append([]model.SourceIdentity(nil), ids...)
	return nil
}

type fakePresenceChecker struct {
	existsByKey map[string]bool
	seen        []model.SourceIdentity
}

func (f *fakePresenceChecker) Exists(_ context.Context, identity model.SourceIdentity) (bool, error) {
	f.seen = append(f.seen, identity)
	return f.existsByKey[identity.Key()], nil
}
