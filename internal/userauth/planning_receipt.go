package userauth

import (
	"context"
	"encoding/json"
)

type planningReceiptKey struct{}

// PlanningReceipt carries a transaction's projection alongside the legacy ID.
// Never fill missing data from a later read, which may reflect another edit.
type PlanningReceipt struct {
	ConversionType string  `json:"conversionType"`
	ID             string  `json:"id"`
	Action         string  `json:"action"`
	TeamKey        string  `json:"teamKey"`
	Title          *string `json:"title"`
	KeyNumber      string  `json:"keyNumber"`
	BranchName     string  `json:"branchName"`
	ReviewUnlinked *int    `json:"review_unlinked"`
	Status         int     `json:"status_code"`
	LabelStatuses  []*int  `json:"labelStatuses"`
}

func planningAction(input any) string {
	switch q := input.(type) {
	case BacklogChange:
		switch q.Action {
		case "CREATE", "CONVERT", "TO_BACKLOG", "TO_INTAKE", "LABELS", "UPDATE", "SECTION_RENAME", "SECTION_MOVE":
			return q.Action
		}
	case MeetingChange:
		if q.Action == "CONVERT_CARD" {
			return q.Action
		}
	case IntakeChange:
		if q.Action == "APPROVE" || q.Action == "REVIEW_UNLINK" || q.Action == "UPDATE" {
			return q.Action
		}
	}
	return ""
}

func WithPlanningReceipt(ctx context.Context, input any) (context.Context, *PlanningReceipt) {
	if planningAction(input) == "" {
		return ctx, nil
	}
	r := new(PlanningReceipt)
	return context.WithValue(ctx, planningReceiptKey{}, r), r
}

func requestPlanningReceipt(ctx context.Context, input any, payload map[string]any) *PlanningReceipt {
	r, _ := ctx.Value(planningReceiptKey{}).(*PlanningReceipt)
	if r == nil || planningAction(input) == "" {
		return nil
	}
	*r = PlanningReceipt{}
	ext, _ := payload["extensions"].(map[string]string)
	if ext == nil {
		ext = map[string]string{}
		payload["extensions"] = ext
	}
	ext["riidoPlanning"] = "full"
	return r
}

func (r *PlanningReceipt) capture(raw []byte, id string) {
	*r = PlanningReceipt{}
	var envelope struct {
		Extensions struct{ RiidoPlanning PlanningReceipt }
	}
	if json.Unmarshal(raw, &envelope) == nil && id != "" && envelope.Extensions.RiidoPlanning.ID == id {
		*r = envelope.Extensions.RiidoPlanning
	}
}

func (r *PlanningReceipt) AddTo(out map[string]any, input any) {
	if r == nil {
		return
	}
	id := out["id"]
	if _, ok := input.(MeetingChange); ok {
		id = out["work_id"]
	}
	if r.ID == "" || r.ID != id || r.Action != planningAction(input) || !r.addConfirmed(out, input) {
		out["planningDataWarning"] = "변경은 저장됐지만 해당 요청의 저장 시점 정보를 확인할 수 없습니다."
	}
}

func (r *PlanningReceipt) addConfirmed(out map[string]any, input any) bool {
	if r.Action == "APPROVE" || r.Action == "CONVERT_CARD" {
		return r.addConversion(out, input)
	}
	if r.Action == "UPDATE" || r.Action == "SECTION_RENAME" || r.Action == "SECTION_MOVE" {
		if r.Status < 200 || r.Status > 299 {
			return false
		}
		switch q := input.(type) {
		case BacklogChange:
			out["team_id"] = q.TeamID
			if q.Action == "UPDATE" {
				out["backlog_id"] = r.ID
			} else {
				out["section_id"] = r.ID
			}
		case IntakeChange:
			out["intake_id"], out["team_id"] = r.ID, q.TeamID
		}
		out["success"], out["status_code"] = true, r.Status
		return true
	}
	switch q := input.(type) {
	case IntakeChange:
		if r.ReviewUnlinked == nil || (*r.ReviewUnlinked != 0 && *r.ReviewUnlinked != 1) || r.ID != q.IntakeID {
			return false
		}
		out["review_unlinked"], out["item_preserved"] = *r.ReviewUnlinked, true
		out["review_id"], out["intake_id"], out["team_id"] = q.ReviewID, q.IntakeID, q.TeamID
	case BacklogChange:
		if r.Action != "CREATE" && r.ID != q.BacklogID {
			return false
		}
		if r.Action == "LABELS" {
			return r.addLabels(out, q)
		}
		if r.Title == nil {
			return false
		}
		out["title"] = *r.Title
		switch r.Action {
		case "CREATE":
			out["backlogId"] = r.ID
		case "CONVERT":
			out["componentId"], out["keyNumber"], out["branchName"] = r.ID, r.KeyNumber, r.BranchName
		case "TO_BACKLOG":
			out["component_id"], out["stage"], out["backlogId"] = q.BacklogID, "backlog", r.ID
		case "TO_INTAKE":
			out["component_id"], out["stage"], out["intakeId"] = q.BacklogID, "intake", r.ID
		}
	default:
		return false
	}
	out["success"] = true
	return true
}

func (r *PlanningReceipt) addConversion(out map[string]any, input any) bool {
	if r.Title == nil || r.Status != 200 {
		return false
	}
	switch q := input.(type) {
	case IntakeChange:
		switch {
		case q.Destination == "backlog" && r.ConversionType == "backlog":
			out["backlogId"], out["componentId"] = r.ID, nil
		case q.Destination == "task" && r.ConversionType == "component":
			out["componentId"], out["backlogId"] = r.ID, nil
		default:
			return false
		}
		out["intake_id"], out["team_id"] = q.IntakeID, q.TeamID
	case MeetingChange:
		if r.ConversionType != "component" {
			return false
		}
		out["componentId"], out["team_id"] = r.ID, q.TeamID
	default:
		return false
	}
	out["success"], out["status_code"], out["conversionType"] = true, r.Status, r.ConversionType
	out["title"], out["keyNumber"], out["branchName"] = *r.Title, r.KeyNumber, r.BranchName
	return true
}

// The request digest binds the ordered lists. No per-item success is inferred
// from an HTTP status or from a later listing where labels may have changed.
func (r *PlanningReceipt) addLabels(out map[string]any, q BacklogChange) bool {
	if len(r.LabelStatuses) == 0 || len(r.LabelStatuses) != len(q.RemoveLabelIDs)+len(q.AddLabelIDs) {
		return false
	}
	rows := make([]map[string]any, 0, len(r.LabelStatuses))
	success := true
	for _, group := range []struct {
		action string
		labels []string
	}{{"remove", q.RemoveLabelIDs}, {"add", q.AddLabelIDs}} {
		for _, id := range group.labels {
			status := r.LabelStatuses[len(rows)]
			if status == nil || *status != 0 && (*status < 200 || *status > 299) {
				return false
			}
			changed := *status != 0
			row := map[string]any{"action": group.action, "label_id": id, "changed": changed, "success": true}
			if changed {
				row["status_code"] = *status
			} else if group.action == "remove" {
				row["success"], row["error"] = false, "백로그에 연결되지 않은 태그입니다."
				success = false
			}
			rows = append(rows, row)
		}
	}
	out["success"], out["results"], out["backlog_id"], out["team_id"] = success, rows, r.ID, q.TeamID
	return true
}
