package cli

import (
	"bytes"
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/shpdnkti/tcr-cleaner/internal/config"
	"github.com/shpdnkti/tcr-cleaner/internal/model"
	"github.com/shpdnkti/tcr-cleaner/internal/whitelist"
)

func TestRunWhitelistAddSingleEntry(t *testing.T) {
	cfg := config.Config{
		Environment: "tcr-abc123",
		Registry: config.Registry{
			SourceInstanceID: "tcr-abc123",
		},
	}

	var gotRequest whitelist.AddRequest
	var gotResultPath string

	restore := overrideWhitelistAddDeps(whitelistAddDependencies{
		loadConfig: func(path string) (config.Config, error) {
			if path != "config/tcr-abc123.yaml" {
				t.Fatalf("config path = %q", path)
			}
			return cfg, nil
		},
		newStore: func(config.Config) (anyStore, error) {
			return noopStore{}, nil
		},
		newChecker: func(config.Config) (whitelist.SourcePresenceChecker, error) {
			return noopChecker{}, nil
		},
		add: func(_ context.Context, _ config.Config, _ anyStore, _ whitelist.SourcePresenceChecker, request whitelist.AddRequest) (whitelist.Result, error) {
			gotRequest = request
			return whitelist.Result{
				SchemaVersion: 1,
				Environment:   "tcr-abc123",
			}, nil
		},
		writeJSON: func(path string, value any) error {
			gotResultPath = path
			if result, ok := value.(whitelist.Result); !ok || result.SchemaVersion != 1 {
				t.Fatalf("unexpected result payload %#v", value)
			}
			return nil
		},
	})
	defer restore()

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	code := Run(context.Background(), []string{
		"whitelist", "add",
		"--config", "config/tcr-abc123.yaml",
		"--namespace", "blueking",
		"--repository", "stable-charts",
		"--chart", "bk-foo",
		"--version", "1.2.3",
		"--source", "release-ci",
		"--commit", "abc123",
		"--result", "whitelist-add-result.json",
	}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("Run code = %d, stderr = %q", code, stderr.String())
	}
	if got, want := gotResultPath, "whitelist-add-result.json"; got != want {
		t.Fatalf("result path = %q, want %q", got, want)
	}
	wantRequest := whitelist.AddRequest{
		Source: "release-ci",
		Commit: "abc123",
		Entries: []whitelist.EntryRequest{{
			SourceNamespace:  "blueking",
			SourceRepository: "stable-charts",
			ChartName:        "bk-foo",
			ChartVersion:     "1.2.3",
		}},
	}
	if !reflect.DeepEqual(gotRequest, wantRequest) {
		t.Fatalf("request = %#v, want %#v", gotRequest, wantRequest)
	}
}

func TestRunWhitelistAddRejectsAllowAbsentOutsideManualBackfill(t *testing.T) {
	cfg := config.Config{
		Environment: "tcr-abc123",
		Registry: config.Registry{
			SourceInstanceID: "tcr-abc123",
		},
		SourceRepositories: []config.SourceRepository{
			{SourceNamespace: "blueking", SourceRepository: "stable-charts"},
		},
		WhitelistStore: config.WhitelistStore{
			HistoryPrefix: "whitelist/tcr-abc123/history/",
		},
	}

	restore := overrideWhitelistAddDeps(whitelistAddDependencies{
		loadConfig: func(string) (config.Config, error) {
			return cfg, nil
		},
		newStore: func(config.Config) (anyStore, error) {
			return noopStore{}, nil
		},
		newChecker: func(config.Config) (whitelist.SourcePresenceChecker, error) {
			return noopChecker{}, nil
		},
		add:       whitelist.Add,
		writeJSON: func(string, any) error { return nil },
	})
	defer restore()

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	code := Run(context.Background(), []string{
		"whitelist", "add",
		"--config", "config/tcr-abc123.yaml",
		"--namespace", "blueking",
		"--repository", "stable-charts",
		"--chart", "bk-foo",
		"--version", "1.2.3",
		"--source", "release-ci",
		"--allow-absent",
		"--result", "whitelist-add-result.json",
	}, &stdout, &stderr)
	if code != 1 {
		t.Fatalf("Run code = %d, want 1, stderr = %q", code, stderr.String())
	}
	if got := stderr.String(); !strings.Contains(got, "allow_absent is only supported for manual-backfill") {
		t.Fatalf("stderr = %q", got)
	}
}

type noopStore struct{}

func (noopStore) GetLatest(context.Context) (model.Whitelist, error) {
	return model.Whitelist{}, nil
}

func (noopStore) PutHistory(context.Context, string, model.Whitelist) error {
	return nil
}

func (noopStore) PutLatest(context.Context, model.Whitelist) error {
	return nil
}

func (noopStore) VerifyLatestContains(context.Context, []model.SourceIdentity) error {
	return nil
}

type noopChecker struct{}

func (noopChecker) Exists(context.Context, model.SourceIdentity) (bool, error) {
	return true, nil
}
