package userauth

import (
	"context"
	"encoding/json"
	"maps"
	"strings"
	"unicode/utf8"
)

type componentReceiptKey struct{}

// ComponentReceipt is opt-in for one command. An older server still returns
// the confirmed ID even if the additional projection is unavailable.
type ComponentReceipt struct {
	action    string
	relations relationRequest
	fields    map[string]any
}

func WithComponentReceipt(ctx context.Context, enabled bool) (context.Context, *ComponentReceipt) {
	if !enabled {
		return ctx, nil
	}
	r := new(ComponentReceipt)
	return context.WithValue(ctx, componentReceiptKey{}, r), r
}

func requestComponentReceipt(ctx context.Context, input any, payload map[string]any) *ComponentReceipt {
	r, _ := ctx.Value(componentReceiptKey{}).(*ComponentReceipt)
	if r == nil {
		return nil
	}
	r.fields = nil
	r.relations = requestedRelations(input)
	var action string
	switch q := input.(type) {
	case WorkChange:
		action = q.Action
	case ProjectChange:
		action = q.Action
	}
	r.action = action
	if action != "CREATE" && action != "UPDATE" && action != "ARCHIVE" && action != "RESTORE" {
		return nil
	}
	ext, _ := payload["extensions"].(map[string]string)
	if ext == nil {
		ext = map[string]string{}
		payload["extensions"] = ext
	}
	ext["riidoComponent"] = "full"
	if r.relations.requested() {
		ext["riidoRelations"] = "full"
	}
	return r
}

func (r *ComponentReceipt) capture(raw []byte, id string) {
	r.fields = nil
	var resp struct {
		Extensions struct {
			RiidoComponent struct {
				ComponentPriorityID string           `json:"component_priority_id"`
				Score               *float64         `json:"score"`
				Archived            *bool            `json:"archived"`
				ComponentID         string           `json:"componentId"`
				Kind                string           `json:"componentType"`
				Title               *string          `json:"title"`
				KeyNumber           *string          `json:"keyNumber"`
				BranchName          *string          `json:"branchName"`
				UpdatedFields       []string         `json:"updated_fields"`
				Results             []relationResult `json:"results"`
			}
		}
	}
	if json.Unmarshal(raw, &resp) != nil {
		return
	}
	item := resp.Extensions.RiidoComponent
	if r.action == "ARCHIVE" || r.action == "RESTORE" {
		if item.ComponentID == id && (item.Kind == "task" || item.Kind == "subtask") && item.Archived != nil && *item.Archived == (r.action == "ARCHIVE") {
			r.fields = map[string]any{"component_id": id, "component_type": item.Kind, "archived": *item.Archived}
		}
		return
	}
	if item.ComponentID != id || item.Title == nil || item.UpdatedFields == nil {
		return
	}
	if item.Kind != "task" && item.Kind != "subtask" && item.Kind != "project" && item.Kind != "milestone" {
		return
	}
	for _, v := range item.UpdatedFields {
		if v == "" || len(v) > 128 {
			return
		}
	}
	values := map[string]any{"componentId": id, "componentType": item.Kind, "title": *item.Title, "keyNumber": nil, "branchName": nil, "updated_fields": item.UpdatedFields}
	if item.KeyNumber != nil {
		values["keyNumber"] = *item.KeyNumber
	}
	if item.BranchName != nil {
		values["branchName"] = *item.BranchName
	}
	if r.relations.requested() && !r.relations.addConfirmed(values, item.Results, id) {
		values["relationDataWarning"] = relationDataWarning
	}
	if item.Score != nil && *item.Score >= 0 && *item.Score <= 5 && item.ComponentPriorityID != "" && len(item.ComponentPriorityID) <= 128 && !strings.ContainsAny(item.ComponentPriorityID, " \t\r\n") {
		values["component_priority_id"], values["score"] = item.ComponentPriorityID, *item.Score
	}
	r.fields = values
}

func (r *ComponentReceipt) AddTo(out map[string]any) bool {
	if r == nil {
		return false
	}
	if r.fields == nil {
		out["componentDataWarning"] = "변경은 저장됐지만 해당 요청의 저장 시점 정보를 확인할 수 없습니다."
		return false
	}
	maps.Copy(out, r.fields)
	return true
}

func ValidMetadataDescription(text *string, remove bool) bool {
	return text == nil || !remove && utf8.ValidString(*text) && !strings.ContainsRune(*text, 0) && len(*text) <= 1<<20
}
