package standalonecli

import (
	"encoding/json"
	"testing"

	"github.com/teamswyg/riido-daemon/internal/userauth"
)

func TestCLIMutationAgentCommentOutput(t *testing.T) {
	for _, scenario := range []string{"saved", "missing", "direct", "preview"} {
		r := AgentExecutionResult{TeamID: "team", ViaComment: scenario != "direct", DryRun: scenario == "preview", Execution: userauth.AgentResult{TaskID: "work", AgentID: "agent"}}
		if scenario == "saved" {
			r.setCommentResult("comment", &userauth.CommentReceipt{ID: "comment", Status: 201})
		}
		if scenario == "missing" {
			r.setCommentResult("comment", &userauth.CommentReceipt{})
		}
		raw, err := json.Marshal(r)
		var out map[string]any
		if err != nil || json.Unmarshal(raw, &out) != nil {
			t.Fatal(err)
		}
		parent, hasParent := out["parentCommentId"]
		if scenario == "saved" {
			data, _ := out["data"].(map[string]any)
			if !hasParent || parent != nil || out["id"] != "comment" || out["comment_id"] != "comment" || out["status"] != float64(201) || out["status_code"] != float64(201) || out["component_id"] != "work" || out["agent_id"] != "agent" || out["success"] != true || data["commentId"] != "comment" {
				t.Error(string(raw))
			}
		} else if hasParent || out["status"] != nil || out["success"] != nil || out["id"] != nil {
			t.Error(string(raw))
		}
		if scenario == "missing" && (out["comment_id"] != "comment" || out["commentDataWarning"] == nil) {
			t.Error(string(raw))
		}
	}
}
