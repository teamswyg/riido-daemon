package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/userapi"
)

func TestParitySelectedContext(t *testing.T) {
	original := json.RawMessage(`{"id":"x","updatedAt":"s","document":{"id":"d","tip":true}}`)
	yes, score, urgent := true, 0, "high"
	v := userapi.WorkV2{WorkspaceID: "ws", SchemaVersion: "2", CanEdit: &yes, Work: userapi.Work{ID: "x", UpdatedAt: "s", Importance: &score, Urgent: &urgent, Document: &userapi.Document{ID: "d", HTMLContent: "한글"}}}
	for _, bad := range []string{"workspace", "document", "id", "revision", ""} {
		raw := original
		got := v
		switch bad {
		case "workspace":
			got.WorkspaceID = "other"
		case "document":
			got.Document = &userapi.Document{ID: "else"}
		case "id":
			got.ID = "wrong"
		case "revision":
			got.UpdatedAt = "later"
		}
		calls := 0
		err := contextDetailV2(&raw, "ws", "x", true, func() (userapi.WorkV2, error) { calls++; return got, nil })
		if calls != 1 {
			t.Fatal(calls)
		}
		if bad != "" {
			if err == nil || string(raw) != string(original) {
				t.Fatal(bad)
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range []string{`"schemaVersion":"2"`, `"importance":0`, `"urgent":"high"`, `"canEdit":true`, `"backlog":null`, `"has_body":true`, `"HTMLContent_omitted":true`, `"HTMLContent_chars":2`, `"tip":true`} {
			if !strings.Contains(string(raw), s) {
				t.Fatalf("missing %s: %s", s, raw)
			}
		}
		if strings.Contains(string(raw), "한글") || strings.Contains(string(raw), `"HTMLContent":`) {
			t.Fatal("leaked body")
		}
	}
}

func TestParityIntakeFilters(t *testing.T) {
	ids := make([]string, 257)
	for i := range ids {
		ids[i] = fmt.Sprintf("item-%03d", i)
	}
	for _, key := range []string{"--label-ids", "--created-by-ids"} {
		for _, repeat := range []bool{false, true} {
			v := strings.Join(ids, ",")
			if repeat {
				v += "," + ids[0]
			}
			args, e := contextcli.ParseArgs([]string{key, v, "--status", "rejected,open"}, contextcli.ArgSpec{Values: []string{key, "--status"}})
			if e != nil {
				t.Fatal(e)
			}
			f, ok := intakeListFilters(args)
			if ok == repeat || ok && (len(f.Statuses) != 2 || len(f.LabelIDs)+len(f.CreatedByIDs) != 257) {
				t.Fatal("filter", key, repeat)
			}
		}
	}
	if !(userapi.TeamMeetingRequest{WorkspaceID: "ws", TeamID: "team", Page: 1, Limit: 1, Query: strings.Repeat("a", 513)}).Valid() {
		t.Fatal("long meeting search")
	}
}
