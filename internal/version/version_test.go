package version

import (
	"bytes"
	"strings"
	"testing"
)

func TestWriteIncludesVersionCommitAndBuildTime(t *testing.T) {
	var out bytes.Buffer
	err := Write(&out, Info{
		Version:   "v0.1.0",
		Commit:    "abc123",
		BuildTime: "2026-07-07T10:00:00Z",
	})
	if err != nil {
		t.Fatalf("Write returned error: %v", err)
	}
	got := out.String()
	for _, want := range []string{"version: v0.1.0", "commit: abc123", "build_time: 2026-07-07T10:00:00Z"} {
		if !strings.Contains(got, want) {
			t.Fatalf("version output missing %q in %q", want, got)
		}
	}
}
