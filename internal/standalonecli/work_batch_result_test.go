package standalonecli

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/teamswyg/riido-daemon/internal/userauth"
)

func TestCLIMutationBatchResults(t *testing.T) {
	svc, f := newWorkBatchFixture(t, func(f *workBatchFixture, w http.ResponseWriter, c userauth.WorkChange) bool {
		f.receipts[c.Key] = c.ComponentID
		if c.ComponentID == "task-two" {
			return false
		}
		fmt.Fprintf(w, `{"data":{"applyCLIWorkChange":%q},"extensions":{"riidoComponent":{"componentId":%q,"componentType":"task","title":"updated","updated_fields":["labels","members"],"results":[{"action":"add","member_id":"mem","status_code":201},{"action":"add","label_id":"label-id","status_code":201}]}}}`, c.ComponentID, c.ComponentID)
		return true
	})
	q := WorkBatchRequest{WorkspaceID: "workspace-one", TeamID: "team-one", Action: "UPDATE", Key: "results", Targets: []string{"task-one", "task-two"}, Deltas: BatchDeltas{AddMembers: []string{"id:mem", "id:mem2"}, AddLabels: []string{"qa"}}}
	preview, e := svc.WorkBatch(t.Context(), q, "")
	if e != nil {
		t.Fatal(e)
	}
	saved, e := svc.WorkBatch(t.Context(), q, preview.Confirmation)
	if e != nil {
		t.Fatal(e)
	}
	raw, _ := json.Marshal(saved)
	var wire struct {
		Items []struct {
			Status              string
			Results             []map[string]any
			RelationDataWarning string
			Success             *bool
		}
	}
	if json.Unmarshal(raw, &wire) != nil || len(wire.Items) != 2 {
		t.Fatal(string(raw))
	}
	a, b := wire.Items[0], wire.Items[1]
	if a.Status != "saved" || len(a.Results) != 2 || a.Results[0]["member_id"] != "mem" || a.Results[1]["label_id"] != "label-id" || a.Success == nil || !*a.Success || b.Status != "saved" || b.Results != nil || b.Success != nil || b.RelationDataWarning == "" {
		t.Error(string(raw))
	}
	replay, e := svc.WorkBatch(t.Context(), q, "")
	if e != nil || replay.Items[0].Status != "already_saved" || f.attempts["task-one"] != 1 {
		t.Fatal(replay, e)
	}
}
