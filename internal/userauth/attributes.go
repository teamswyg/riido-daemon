package userauth

import (
	"encoding/json"
	"slices"
	"strings"
)

// MaxChangeBytes matches the public JSON body ceiling. Document-specific limits still apply.
const MaxChangeBytes = 25 << 20

var allowedCLIAttributes = map[string][]string{
	"work.update":      strings.Fields("dueOffsetDays templateParticipantPreset templateParticipantIds"),
	"backlog.create":   strings.Fields("content body editorTemplateId memberIds labelIds importances urgents endDate"),
	"backlog.update":   strings.Fields("description startDate expectedStartingDate endDate estimate importance urgent assigneeId backlogOrder"),
	"backlog.convert":  strings.Fields("componentType parentId"),
	"intake.create":    strings.Fields("body endDate assigneeId memberIds editorTemplateId"),
	"intake.update":    strings.Fields("startDate endDate estimate importance urgent assigneeId"),
	"intake.approve":   strings.Fields("title content endDate memberIds parentId componentType"),
	"project.create":   strings.Fields("body content startDate endDate memberIds labelIds teamIds leadMemberId editorTemplateId boardOrder"),
	"project.update":   strings.Fields("teamIds leadMemberId memberIds labelIds addMemberIds removeMemberIds addLabelIds removeLabelIds componentOrder dueOffsetDays templateParticipantPreset templateParticipantIds"),
	"milestone.create": strings.Fields("body content endDate memberIds labelIds editorTemplateId isTemplate boardOrder"),
	"milestone.update": strings.Fields("memberIds labelIds addMemberIds removeMemberIds addLabelIds removeLabelIds componentOrder dueOffsetDays templateParticipantPreset templateParticipantIds"),
}

func ValidCLIAttributes(operation string, fields map[string]any) bool {
	if fields == nil {
		return true
	}
	b, e := json.Marshal(fields)
	if e != nil || len(b) > MaxChangeBytes || len(fields) == 0 {
		return false
	}
	for k := range fields {
		if !slices.Contains(allowedCLIAttributes[operation], k) {
			return false
		}
	}
	if v, present := fields["isTemplate"]; present {
		if _, ok := v.(bool); !ok {
			return false
		}
	}
	if v, present := fields["dueOffsetDays"]; present && v != nil {
		raw, err := json.Marshal(v)
		var offset int
		if err != nil || json.Unmarshal(raw, &offset) != nil || offset < 0 || offset > 999 {
			return false
		}
	}
	preset, hasPreset := fields["templateParticipantPreset"]
	ids, hasIDs := fields["templateParticipantIds"]
	if hasPreset != hasIDs {
		return false
	}
	if hasIDs {
		if preset != nil && preset != "project_creator" && preset != "applying_member" {
			return false
		}
		members, ok := ids.([]any)
		if !ok || operation == "project.update" && (len(members) > 1 || preset != nil && len(members) != 0) {
			return false
		}
		seen := make(map[string]bool, len(members))
		for _, v := range members {
			id, ok := v.(string)
			if !ok || strings.TrimSpace(id) == "" || strings.TrimSpace(id) != id || strings.ContainsRune(id, 0) || seen[id] {
				return false
			}
			seen[id] = true
		}
	}
	if v, present := fields["boardOrder"]; present && v != nil {
		raw, err := json.Marshal(v)
		var order int32
		if err != nil || string(raw) == "null" || json.Unmarshal(raw, &order) != nil {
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
	if len(text) > MaxChangeBytes || json.Unmarshal([]byte(text), &out) != nil || out == nil || !ValidCLIAttributes(operation, out) {
		return nil, false
	}
	return out, true
}
