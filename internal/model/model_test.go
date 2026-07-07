package model

import (
	"encoding/json"
	"testing"
)

func TestSourceIdentityKeyIncludesInstanceRepositoryAndVersion(t *testing.T) {
	id := SourceIdentity{
		SourceInstanceID: "tcr-abc123",
		SourceNamespace:  "blueking",
		SourceRepository: "stable-charts",
		ChartName:        "bk-foo",
		ChartVersion:     "1.2.3",
	}
	if got, want := id.Key(), "tcr-abc123|blueking|stable-charts|bk-foo|1.2.3"; got != want {
		t.Fatalf("Key() = %q, want %q", got, want)
	}
}

func TestCleanupPlanCarriesSchemaVersionAndEnvironment(t *testing.T) {
	plan := CleanupPlan{SchemaVersion: 1, Environment: "tcr-abc123", PlanID: "20260707-100000-tcr-abc123"}
	data, err := json.Marshal(plan)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if decoded["schema_version"].(float64) != 1 || decoded["environment"].(string) != "tcr-abc123" {
		t.Fatalf("unexpected JSON: %s", data)
	}
}

func TestLimitChecksIncludeSourceNamespaceInJSON(t *testing.T) {
	check := ChartLimitCheck{
		SourceNamespace:      "blueking",
		SourceRepository:     "stable-charts",
		ChartName:            "bk-foo",
		ScannedChartVersions: 11,
		DeleteChartVersions:  1,
		MaxCount:             10,
		MaxPercent:           30,
		Passed:               true,
	}
	data, err := json.Marshal(check)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if decoded["source_namespace"] != "blueking" {
		t.Fatalf("unexpected JSON: %s", data)
	}
}
