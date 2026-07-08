package bluekingci

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestBlueKingCIScriptsHaveSafeSyntax(t *testing.T) {
	for _, script := range []string{
		"download-tcr-cleaner.sh",
		"release-register-whitelist.sh",
		"cleanup-plan.sh",
		"cleanup-apply.sh",
	} {
		path := bluekingPath(t, script)
		cmd := exec.Command("bash", "-n", path)
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("bash -n %s: %v\n%s", script, err, output)
		}
	}
}

func TestDownloadScriptUsesPinnedReleaseBinaryWithoutFallback(t *testing.T) {
	script := readBluekingFile(t, "download-tcr-cleaner.sh")

	assertContains(t, script, "is_semver_tag")
	assertContains(t, script, "refusing floating latest release")
	assertContains(t, script, "/releases/download/${TCR_CLEANER_VERSION}/tcr-cleaner-linux-amd64")
	assertContains(t, script, "\"${TCR_CLEANER_BINARY}\" version")
	assertNotContains(t, script, "releases/latest")
	assertNotContains(t, script, "go build")
	assertNotContains(t, script, "sha256")
	assertNotContains(t, script, "shasum")
}

func TestDownloadScriptRejectsLatestBeforeNetwork(t *testing.T) {
	output, err := runBluekingScript(t, "download-tcr-cleaner.sh",
		"TCR_CLEANER_VERSION=latest",
		"TCR_CLEANER_BIN_DIR="+t.TempDir(),
	)
	if err == nil {
		t.Fatalf("download script succeeded unexpectedly:\n%s", output)
	}
	assertContains(t, output, "refusing floating latest release")
}

func TestReleaseRegistrationRunsWhitelistAddOnlyAfterExternalPublishGate(t *testing.T) {
	script := readBluekingFile(t, "release-register-whitelist.sh")
	docs := readBluekingFile(t, "README.md")

	assertContains(t, script, "EXTERNAL_PUBLISH_SUCCEEDED")
	assertBefore(t, script, "external publishing has not succeeded", "whitelist add")
	assertContains(t, script, "download-tcr-cleaner.sh")
	assertContains(t, script, "whitelist add")
	assertContains(t, script, "--source")
	assertContains(t, script, "--result")
	assertContains(t, docs, "after external publishing succeeds")
	assertContains(t, docs, "whitelist add")
}

func TestReleaseRegistrationRejectsFailedExternalPublishBeforeDownload(t *testing.T) {
	output, err := runBluekingScript(t, "release-register-whitelist.sh",
		"TCR_CLEANER_VERSION=v0.1.0",
		"TCR_CLEANER_CONFIG=config/tcr-abc123.yaml",
		"EXTERNAL_PUBLISH_SUCCEEDED=false",
		"TCR_CLEANER_BIN_DIR="+t.TempDir(),
	)
	if err == nil {
		t.Fatalf("release registration script succeeded unexpectedly:\n%s", output)
	}
	assertContains(t, output, "external publishing has not succeeded")
}

func TestScheduledCleanupPlanAndApplyRequireHumanPlanIDConfirmation(t *testing.T) {
	planScript := readBluekingFile(t, "cleanup-plan.sh")
	applyScript := readBluekingFile(t, "cleanup-apply.sh")
	docs := readBluekingFile(t, "README.md")

	assertContains(t, planScript, "download-tcr-cleaner.sh")
	assertContains(t, planScript, "plan")
	assertContains(t, planScript, "--output")
	assertContains(t, planScript, "cleanup-plan.json")
	assertContains(t, planScript, "--report")
	assertContains(t, planScript, "cleanup-report.md")

	assertContains(t, applyScript, "TCR_CLEANER_CONFIRM_PLAN_ID")
	assertContains(t, applyScript, "apply")
	assertContains(t, applyScript, "--confirm-plan-id")
	assertContains(t, applyScript, "cleanup-apply-result.json")
	assertContains(t, applyScript, "cleanup-apply-report.md")

	assertContains(t, docs, "Manual approval")
	assertContains(t, docs, "plan_id")
	assertContains(t, docs, "no-op cleanup plan")
}

func TestCleanupApplyRejectsPlaceholderPlanIDBeforeDownload(t *testing.T) {
	output, err := runBluekingScript(t, "cleanup-apply.sh",
		"TCR_CLEANER_VERSION=v0.1.0",
		"TCR_CLEANER_CONFIG=config/tcr-abc123.yaml",
		"TCR_CLEANER_CONFIRM_PLAN_ID=TODO",
		"TCR_CLEANER_BIN_DIR="+t.TempDir(),
	)
	if err == nil {
		t.Fatalf("cleanup apply script succeeded unexpectedly:\n%s", output)
	}
	assertContains(t, output, "exact approved plan_id")
}

func TestBlueKingPipelinesKeepPolicyInRepoConfigAndSecretsRuntimeOnly(t *testing.T) {
	download := readBluekingFile(t, "download-tcr-cleaner.sh")
	release := readBluekingFile(t, "release-register-whitelist.sh")
	plan := readBluekingFile(t, "cleanup-plan.sh")
	apply := readBluekingFile(t, "cleanup-apply.sh")
	docs := readBluekingFile(t, "README.md")

	combinedScripts := strings.Join([]string{download, release, plan, apply}, "\n")
	assertContains(t, docs, "runtime inputs")
	assertContains(t, docs, "config/tcr-abc123.yaml")
	assertContains(t, docs, "binary download")
	assertContains(t, docs, "fail closed")
	assertContainsCollapsed(t, docs, "without a source-build or cached-binary fallback")

	assertNotContains(t, combinedScripts, "TCR_SECRET_ID=")
	assertNotContains(t, combinedScripts, "TCR_SECRET_KEY=")
	assertNotContains(t, combinedScripts, "BK_ARTIFACT_TOKEN=")
	assertNotContains(t, combinedScripts, "go test")
	assertNotContains(t, combinedScripts, "go build")
}

func runBluekingScript(t *testing.T, name string, env ...string) (string, error) {
	t.Helper()
	cmd := exec.Command("bash", bluekingPath(t, name))
	cmd.Env = append(os.Environ(), env...)
	output, err := cmd.CombinedOutput()
	return string(output), err
}

func readBluekingFile(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(bluekingPath(t, name))
	if err != nil {
		t.Fatalf("read %s: %v", name, err)
	}
	return string(data)
}

func bluekingPath(t *testing.T, name string) string {
	t.Helper()
	return filepath.Join("..", "..", "ci", "blueking", name)
}

func assertContains(t *testing.T, haystack, needle string) {
	t.Helper()
	if !strings.Contains(haystack, needle) {
		t.Fatalf("expected content to contain %q", needle)
	}
}

func assertNotContains(t *testing.T, haystack, needle string) {
	t.Helper()
	if strings.Contains(haystack, needle) {
		t.Fatalf("expected content not to contain %q", needle)
	}
}

func assertContainsCollapsed(t *testing.T, haystack, needle string) {
	t.Helper()
	collapsedHaystack := strings.Join(strings.Fields(haystack), " ")
	collapsedNeedle := strings.Join(strings.Fields(needle), " ")
	if !strings.Contains(collapsedHaystack, collapsedNeedle) {
		t.Fatalf("expected normalized content to contain %q", needle)
	}
}

func assertBefore(t *testing.T, haystack, first, second string) {
	t.Helper()
	firstIndex := strings.Index(haystack, first)
	secondIndex := strings.Index(haystack, second)
	if firstIndex == -1 || secondIndex == -1 {
		t.Fatalf("expected %q and %q to both be present", first, second)
	}
	if firstIndex > secondIndex {
		t.Fatalf("expected %q to appear before %q", first, second)
	}
}
