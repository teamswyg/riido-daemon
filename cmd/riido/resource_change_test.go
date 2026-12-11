package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestResourceChangeDryRun(t *testing.T) {
	file := filepath.Join(t.TempDir(), "메모.txt")
	if err := os.WriteFile(file, []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name  string
		args  []string
		valid bool
	}{
		{"link", []string{"add-link", "--url", "https://example.invalid/guide", "--title", "가이드"}, true},
		{"unlink", []string{"remove-link", "--link-id", "link-one"}, true},
		{"file", []string{"upload", "--file", file}, true},
		{"invalid URL", []string{"add-link", "--url", "not-an-address"}, false},
		{"missing link ID", []string{"remove-link"}, false},
		{"unrelated option", []string{"remove-link", "--url", "https://example.invalid"}, false},
		{"directory", []string{"upload", "--file", filepath.Dir(file)}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newContextHarness(t, nil)
			err := runResource(h.io, append(tc.args, "--work", "RD-2", "--workspace", "workspace-one", "--team-id", "team-one", "--profile", "production", "--dry-run", "--json"))
			if (err == nil) != tc.valid {
				t.Fatalf("want valid %v, got %v", tc.valid, err)
			}
			if !tc.valid {
				return
			}
			var out struct {
				Data struct {
					DryRun         bool
					Work, FileName string
					FileSize       int64
				}
			}
			if err := json.Unmarshal(h.stdout.Bytes(), &out); err != nil || !out.Data.DryRun || out.Data.Work != "RD-2" {
				t.Fatalf("unexpected plan %s", h.stdout.String())
			}
			if tc.name == "file" && (out.Data.FileName != "메모.txt" || out.Data.FileSize != 5) {
				t.Fatal("missing selected file")
			}
		})
	}
}
