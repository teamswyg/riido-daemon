package main

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestWorkRelationChangePreview(t *testing.T) {
	const linked = "https://app.riido.io/workspace-one/teams/RD/tasks/target-one"
	for _, tc := range []struct {
		name, action, source, target, kind, wantDuplicate string
		ok                                                bool
	}{
		{"blocking", "add", "RD-12", "RD-13", "blocking", "", true},
		{"inverse", "remove", "RD-13", "RD-12", "blocked-by", "", true},
		{"related", "add", "RD-12", "RD-13", "related-to", "", true},
		{"target duplicate", "add", "RD-12", linked, "has-duplicate", "target-one", true},
		{"source duplicate", "add", "RD-12", "RD-13", "duplicated-of", "RD-12", true},
		{"unlink duplicate", "remove", "RD-12", linked, "has-duplicate", "", true},
		{"unknown type", "add", "RD-12", "RD-13", "depends", "", false},
		{"workspace mismatch", "add", "RD-12", strings.Replace(linked, "workspace-one", "workspace-two", 1), "related-to", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newContextHarness(t, nil)
			err := runWork(h.io, []string{"relations", tc.action, tc.source, tc.target, "--type", tc.kind, "--workspace", "workspace-one", "--team-id", "source-team", "--target-team-id", "target-team", "--profile", "production", "--dry-run", "--json"})
			if !tc.ok {
				if err == nil {
					t.Fatal("expected usage error")
				}
				return
			}
			var out struct {
				Data struct {
					Action, Type, Source, Target, Duplicate, TargetTeamID string
					DryRun                                                bool
				}
			}
			if err != nil || json.Unmarshal(h.stdout.Bytes(), &out) != nil || out.Data.Action != tc.action || out.Data.Type != tc.kind || out.Data.Source != tc.source || out.Data.Duplicate != tc.wantDuplicate || out.Data.TargetTeamID != "target-team" || !out.Data.DryRun {
				t.Fatalf("%v: %s", err, h.stdout.String())
			}
		})
	}
}
