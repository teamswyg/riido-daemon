package userapi

import "encoding/json"

// Preserve the distinction between an absent nextPage and an explicit null.
// The hierarchy's native meta is authoritative even when a wrapper has defaults.
func (q InspectRequest) pageInfo(data, meta json.RawMessage, returned int) map[string]any {
	if len(meta) > 0 && string(meta) != "null" {
		data = meta
	}
	var source struct{ Total, NextPage json.RawMessage }
	_ = json.Unmarshal(data, &source)
	info := map[string]any{"page": q.Page, "limit": q.Limit, "returned": returned, "complete": nil}
	if source.Total != nil {
		info["total"] = source.Total
	}
	if source.NextPage != nil {
		last := string(source.NextPage) == "null"
		info["has_next"], info["complete"] = !last, last
	}
	return info
}

func browseFields(value any, keys ...string) any {
	obj, ok := value.(map[string]any)
	if !ok {
		return value
	}
	result := map[string]any{}
	for _, k := range keys {
		if v, ok := obj[k]; ok {
			result[k] = v
		}
	}
	return result
}

func compactHierarchy(item map[string]any) map[string]any {
	result := browseFields(item, "id", "componentType", "keyNumber", "title", "endDate", "isDone", "isArchived", "documentNonEmpty", "commentsCount", "subtasksCount", "totalPriorityScore", "updatedAt", "archivedDate").(map[string]any)
	if v, ok := item["status"]; ok {
		result["status"] = browseFields(v, "id", "statusName", "statusType")
	}
	if v, ok := item["task"]; ok {
		result["task"] = browseFields(v, "id", "keyNumber", "title")
	}
	for _, k := range []string{"project", "milestone"} {
		if v, ok := item[k]; ok {
			if obj, ok := v.(map[string]any); ok {
				v = obj["id"]
			}
			result[k+"Id"] = v
		}
	}
	for src, dst := range map[string]string{"componentMembers": "assignees", "componentLabels": "labels"} {
		input, exists := item[src]
		if !exists {
			continue
		}
		rows, ok := input.([]any)
		if !ok {
			result[dst] = nil
			continue
		}
		values := make([]map[string]any, 0, len(rows))
		for _, raw := range rows {
			row, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			if src == "componentLabels" {
				label, _ := row["label"].(map[string]any)
				values = append(values, map[string]any{"id": label["id"], "labelName": label["labelName"]})
				continue
			}
			tm, _ := row["teamMember"].(map[string]any)
			wm, _ := row["workspaceMember"].(map[string]any)
			profile, _ := tm["workspaceProfile"].(map[string]any)
			nick := profile["nickname"]
			if nick == nil || nick == "" {
				nick = wm["nickname"]
			}
			member := map[string]any{"nickname": nick, "teamMemberId": tm["id"]}
			if id, ok := wm["id"].(string); ok && id != "" {
				member["workspaceMemberId"] = id
			}
			values = append(values, member)
		}
		result[dst] = values
	}
	return result
}
