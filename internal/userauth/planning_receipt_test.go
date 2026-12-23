package userauth

import (
	"fmt"
	"testing"
)

func TestPlanningReceiptUnlink(t *testing.T) {
	q := IntakeChange{Action: "REVIEW_UNLINK", IntakeID: "i", ReviewID: "r", TeamID: "t"}
	ctx, r := WithPlanningReceipt(t.Context(), q)
	payload := map[string]any{}
	if requestPlanningReceipt(ctx, q, payload) != r || payload["extensions"].(map[string]string)["riidoPlanning"] != "full" {
		t.Fatal("missing request")
	}
	for _, count := range []int{0, 1, 2, -1} {
		out := map[string]any{"id": "i"}
		r.capture([]byte(fmt.Sprintf(`{"extensions":{"riidoPlanning":{"id":"i","action":"REVIEW_UNLINK","review_unlinked":%d}}}`, count)), "i")
		r.AddTo(out, q)
		if count == 0 || count == 1 {
			if out["review_unlinked"] != count || out["item_preserved"] != true || out["review_id"] != "r" || out["intake_id"] != "i" {
				t.Fatal(out)
			}
		} else if out["review_unlinked"] != nil || out["planningDataWarning"] == nil {
			t.Fatal(out)
		}
	}
	for _, body := range []string{`{}`, `{"extensions":{"riidoPlanning":{"id":"i","action":"REVIEW_UNLINK"}}}`, `{"extensions":{"riidoPlanning":{"id":"x","action":"REVIEW_UNLINK","review_unlinked":1}}}`} {
		out := map[string]any{"id": "i"}
		r.capture([]byte(body), "i")
		r.AddTo(out, q)
		if out["review_unlinked"] != nil || out["item_preserved"] != nil || out["planningDataWarning"] == nil {
			t.Fatal(out)
		}
	}
}
func TestPlanningReceiptConversion(t *testing.T) {
	for _, stage := range []struct{ action, stage, field string }{{"TO_BACKLOG", "backlog", "backlogId"}, {"TO_INTAKE", "intake", "intakeId"}} {
		q := BacklogChange{Action: stage.action, BacklogID: "c"}
		_, r := WithPlanningReceipt(t.Context(), q)
		r.capture([]byte(fmt.Sprintf(`{"extensions":{"riidoPlanning":{"id":"c","action":"%s","title":"saved"}}}`, q.Action)), "c")
		out := map[string]any{"id": "c", "idempotencyKey": "key"}
		r.AddTo(out, q)
		if out["component_id"] != "c" || out[stage.field] != "c" || out["stage"] != stage.stage || out["title"] != "saved" || out["idempotencyKey"] != "key" {
			t.Fatal(out)
		}
	}
}
func TestPlanningReceiptLabelOrder(t *testing.T) {
	q := BacklogChange{Action: "LABELS", BacklogID: "c", RemoveLabelIDs: []string{"r", "missing"}, AddLabelIDs: []string{"a"}}
	_, r := WithPlanningReceipt(t.Context(), q)
	r.capture([]byte(`{"extensions":{"riidoPlanning":{"id":"c","action":"LABELS","labelStatuses":[200,0,201]}}}`), "c")
	out := map[string]any{"id": "c"}
	r.AddTo(out, q)
	rows, ok := out["results"].([]map[string]any)
	if !ok || len(rows) != 3 || rows[0]["status_code"] != 200 || rows[2]["status_code"] != 201 || rows[0]["action"] != "remove" || rows[0]["label_id"] != "r" || rows[1]["success"] != false || rows[2]["action"] != "add" || rows[2]["label_id"] != "a" || out["success"] != false {
		t.Fatal(out)
	}
	q.AddLabelIDs = nil
	out = map[string]any{"id": "c"}
	r.AddTo(out, q)
	if out["results"] != nil || out["planningDataWarning"] == nil {
		t.Fatal("mismatched receipt")
	}
}

func TestPlanningReceiptUpdates(t *testing.T) {
	for _, tc := range []struct {
		q     any
		field string
	}{
		{BacklogChange{Action: "UPDATE", BacklogID: "a"}, "backlog_id"},
		{BacklogChange{Action: "SECTION_RENAME", SectionID: "a"}, "section_id"},
		{IntakeChange{Action: "UPDATE", IntakeID: "a"}, "intake_id"},
	} {
		_, r := WithPlanningReceipt(t.Context(), tc.q)
		r.capture([]byte(fmt.Sprintf(`{"extensions":{"riidoPlanning":{"id":"a","action":"%s","status_code":200}}}`, planningAction(tc.q))), "a")
		out := map[string]any{"id": "a"}
		r.AddTo(out, tc.q)
		if out[tc.field] != "a" || out["success"] != true || out["status_code"] != 200 {
			t.Fatal(out)
		}
	}
}
