package main

import (
	"testing"

	"github.com/teamswyg/riido-daemon/internal/userauth"
)

func TestCLIMutationSequencedRelations(t *testing.T) {
	first, second, third := "one", "two", "three"
	step := func(member, status string) workEditStep {
		s := workEditStep{Changes: userauth.WorkFields{AddMember: &member}, Status: status}
		if status == "saved" {
			s.Result = map[string]any{"component_id": "task", "team_id": "team", "workspace_id": "ws", "atomic": true, "success": true, "results": []map[string]any{{"action": "add", "member_id": member, "success": true}}}
		}
		return s
	}
	for _, scenario := range []string{"saved", "failed", "missing"} {
		steps := []workEditStep{step(first, "saved"), step(second, "saved"), step(third, "saved")}
		switch scenario {
		case "failed":
			steps[1], steps[2] = step(second, "unconfirmed"), step(third, "not_attempted")
		case "missing":
			steps[1].Result = map[string]any{"componentDataWarning": "legacy"}
		}
		out := map[string]any{"atomic": false}
		collectWorkRelationResults(out, steps)
		rows, _ := out["results"].([]map[string]any)
		if out["atomic"] != false || out["component_id"] != "task" || len(rows) == 0 || rows[0]["member_id"] != "one" {
			t.Fatal(scenario, out)
		}
		switch scenario {
		case "saved":
			if len(rows) != 3 || out["success"] != true {
				t.Error(out)
			}
		case "failed":
			if len(rows) != 1 || out["success"] != false {
				t.Error(out)
			}
		case "missing":
			if len(rows) != 2 || out["success"] != nil || out["relationDataWarning"] == nil {
				t.Error(out)
			}
		}
	}
}
