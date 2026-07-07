package jsonfile

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWriteReplacesJSONAndLeavesNoTempFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "plan.json")
	if err := os.WriteFile(path, []byte("{\"stale\":true}\n"), 0600); err != nil {
		t.Fatalf("write stale file: %v", err)
	}

	value := struct {
		Name string `json:"name"`
	}{
		Name: "fresh",
	}
	if err := Write(path, value); err != nil {
		t.Fatalf("Write error = %v", err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile error = %v", err)
	}
	if got, want := string(data), "{\n  \"name\": \"fresh\"\n}\n"; got != want {
		t.Fatalf("file contents = %q, want %q", got, want)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir error = %v", err)
	}
	for _, entry := range entries {
		if entry.Name() != "plan.json" && strings.Contains(entry.Name(), "plan.json") {
			t.Fatalf("unexpected temp file left behind: %q", entry.Name())
		}
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("Stat error = %v", err)
	}
	if got := info.Mode().Perm(); got != 0600 {
		t.Fatalf("file mode = %v, want 0600", got)
	}
}
