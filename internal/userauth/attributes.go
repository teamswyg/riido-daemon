package userauth

import (
	"encoding/json"
	"slices"
	"strings"
)

var allowedCLIAttributes = map[string][]string{
	"backlog.create":   strings.Fields("content body editorTemplateId memberIds labelIds importances urgents endDate"),
	"backlog.update":   strings.Fields("description startDate expectedStartingDate endDate estimate importance urgent assigneeId backlogOrder"),
	"backlog.convert":  strings.Fields("componentType parentId"),
	"intake.create":    strings.Fields("body endDate assigneeId memberIds editorTemplateId"),
	"intake.update":    strings.Fields("startDate endDate estimate importance urgent assigneeId"),
	"intake.approve":   strings.Fields("title content endDate memberIds parentId componentType"),
	"project.create":   strings.Fields("body content startDate endDate memberIds labelIds teamIds leadMemberId editorTemplateId"),
	"project.update":   strings.Fields("teamIds leadMemberId memberIds labelIds addMemberIds removeMemberIds addLabelIds removeLabelIds componentOrder"),
	"milestone.create": strings.Fields("body content endDate memberIds labelIds editorTemplateId"),
	"milestone.update": strings.Fields("memberIds labelIds addMemberIds removeMemberIds addLabelIds removeLabelIds componentOrder"),
}

func ValidCLIAttributes(operation string, fields map[string]any) bool {
	if fields == nil {
		return true
	}
	b, e := json.Marshal(fields)
	if e != nil || len(b) > 256<<10 || len(fields) == 0 {
		return false
	}
	for k := range fields {
		if !slices.Contains(allowedCLIAttributes[operation], k) {
			return false
		}
	}
	if v, present := fields["componentOrder"]; present {
		// CLI JSON and GraphQL decode the same index into different number types.
		raw, err := json.Marshal(v)
		var index int32
		if err != nil || string(raw) == "null" || json.Unmarshal(raw, &index) != nil || index < 0 {
			return false
		}
	}
	for _, pair := range [][2]string{{"expectedStartingDate", "startDate"}, {"body", "content"}, {"editorTemplateId", "body"}, {"editorTemplateId", "content"}} {
		_, a := fields[pair[0]]
		_, b := fields[pair[1]]
		if a && b {
			return false
		}
	}
	return true
}

func ParseCLIAttributes(operation, text string) (map[string]any, bool) {
	var out map[string]any
	if len(text) > 256<<10 || json.Unmarshal([]byte(text), &out) != nil || out == nil || !ValidCLIAttributes(operation, out) {
		return nil, false
	}
	return out, true
}
