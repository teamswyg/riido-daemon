package main

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestComponentMetadataPreview(t *testing.T) {
	for _, tc := range []struct {
		args  []string
		key   string
		value any
	}{
		{[]string{"--metadata-description", "description", "--return-component-data", "true"}, "metadataDescription", "description"},
		{[]string{"--clear-metadata-description"}, "clearMetadataDescription", true},
		{[]string{"--status-id", "cancel", "--cancellation-reason", "duplicate"}, "cancellationReason", "duplicate"},
	} {
		h := newContextHarness(t, nil)
		args := append([]string{"update", "RD-22", "--workspace", "ws", "--team-id", "t", "--dry-run", "--json"}, tc.args...)
		if err := runWork(h.io, args); err != nil {
			t.Fatalf("%v %s", err, h.stdout.String())
		}
		var resp struct {
			Data struct{ Changes map[string]any }
		}
		if err := json.Unmarshal(h.stdout.Bytes(), &resp); err != nil || resp.Data.Changes[tc.key] != tc.value || resp.Data.Changes["description"] != nil {
			t.Fatalf("bad preview %s", h.stdout.String())
		}
	}
	for _, flags := range [][]string{{"--metadata-description", "meta", "--clear-metadata-description"}, {"--cancellation-reason", "cancel"}, {"--status-id", "id", "--cancellation-reason", " "}, {"--title", "title", "--return-component-data", "yes"}} {
		h := newContextHarness(t, nil)
		if err := runWork(h.io, append([]string{"update", "RD-22", "--workspace", "ws", "--team-id", "t", "--dry-run", "--json"}, flags...)); err == nil {
			t.Fatal(flags)
		}
	}
}

func TestWorkDescriptionMiBLimit(t *testing.T) {
	for _, n := range []int{131073, 1 << 20, 1<<20 + 1} {
		_, err := readWorkDescription("-", strings.NewReader(strings.Repeat("a", n)))
		if (err != nil) != (n > 1<<20) {
			t.Fatalf("size %d, error %v", n, err)
		}
	}
}

func TestWorkInstantPreview(t *testing.T) {
	h := newContextHarness(t, nil)
	err := runWork(h.io, []string{"update", "RD-22", "--start-date", "2026-12-12T11:01:02.123456+09:00", "--end-date", "2026-12-12T11:10:21", "--workspace", "ws", "--team-id", "t", "--dry-run", "--json"})
	if err != nil || !strings.Contains(h.stdout.String(), "2026-12-12T02:01:02.123Z") || !strings.Contains(h.stdout.String(), "2026-12-12T11:10:21.000Z") {
		t.Fatalf("%v %s", err, h.stdout.String())
	}
}

func TestRIID9494MultipleDeltas(t *testing.T) {
	h := newContextHarness(t, nil)
	args := []string{"update", "RD-22", "--workspace", "ws", "--team-id", "t", "--add-member", "id:one", "--add-member", "id:two", "--remove-member", "id:other", "--dry-run", "--json"}
	if err := runWork(h.io, args); err != nil {
		t.Fatal(err, h.stdout.String())
	}
	var out struct {
		Data struct{ Steps []workEditStep }
	}
	if err := json.Unmarshal(h.stdout.Bytes(), &out); err != nil || len(out.Data.Steps) != 3 || out.Data.Steps[0].Changes.RemoveMember == nil {
		t.Fatal(h.stdout.String())
	}
	for _, kind := range []string{"project", "milestone"} {
		args = []string{"edit", "proj", "--workspace", "ws", "--expected-updated-at", "2026-01-01T00:00:00Z", "--add-member", "one", "--add-member", "two", "--remove-member", "other", "--remove-label", "x", "--remove-label", "y", "--dry-run", "--json"}
		h = newContextHarness(t, nil)
		if err := runProjectManagement(h.io, kind, args); err != nil || !strings.Contains(h.stdout.String(), "addMemberIds") || !strings.Contains(h.stdout.String(), "removeLabelIds") {
			t.Fatal(err, h.stdout.String())
		}
		h = newContextHarness(t, nil)
		if err := runProjectManagement(h.io, kind, append(args, "--remove-member", "one")); err == nil {
			t.Fatal("contradictory delta accepted")
		}
	}
}
