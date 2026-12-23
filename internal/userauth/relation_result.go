package userauth

import "slices"

const relationDataWarning = "변경은 저장됐지만 참여자 또는 라벨의 ID별 결과를 확인할 수 없습니다."

type relationID struct {
	Action   string `json:"action"`
	MemberID string `json:"member_id"`
	LabelID  string `json:"label_id"`
}

type relationResult struct {
	relationID
	Status *int `json:"status_code"`
}

type relationRequest struct {
	workspace, team string
	members, labels *[]string
	expected        map[relationID]bool
}

// Track the final IDs submitted to GraphQL, after resolving selectors.
// Replacement lists have different semantics from explicit additions/removals.
func requestedRelations(input any) relationRequest {
	var r relationRequest
	var attributes map[string]any
	var addMember, removeMember, addLabel, removeLabel *string
	switch q := input.(type) {
	case WorkChange:
		if q.Action != "UPDATE" {
			return r
		}
		r.workspace, r.team = q.WorkspaceID, q.TeamID
		r.members, r.labels = q.MemberIDs, q.LabelIDs
		addMember, removeMember, addLabel, removeLabel = q.AddMember, q.RemoveMember, q.AddLabel, q.RemoveLabel
	case ProjectChange:
		if q.Action != "UPDATE" {
			return r
		}
		r.workspace, attributes = q.WorkspaceID, q.Attributes
		r.members, r.labels = projectReplacement(attributes["memberIds"]), projectReplacement(attributes["labelIds"])
		addMember, removeMember, addLabel, removeLabel = q.AddMember, q.RemoveMember, q.AddLabel, q.RemoveLabel
	default:
		return r
	}
	r.expected = map[relationID]bool{}
	for _, group := range []struct {
		action, key string
		single      *string
	}{
		{"remove", "MemberIds", removeMember},
		{"add", "MemberIds", addMember},
		{"remove", "LabelIds", removeLabel},
		{"add", "LabelIds", addLabel},
	} {
		record := func(id string) {
			item := relationID{Action: group.action}
			if group.key == "MemberIds" {
				item.MemberID = id
			} else {
				item.LabelID = id
			}
			r.expected[item] = true
		}
		if group.single != nil {
			record(*group.single)
		}
		ids, _ := attributes[group.action+group.key].([]any)
		for _, v := range ids {
			if id, ok := v.(string); ok {
				record(id)
			}
		}
	}
	return r
}

func projectReplacement(value any) *[]string {
	values, ok := value.([]any)
	if !ok {
		return nil
	}
	ids := make([]string, 0, len(values))
	for _, v := range values {
		id, ok := v.(string)
		if !ok {
			return nil
		}
		ids = append(ids, id)
	}
	return &ids
}

func (q relationRequest) requested() bool {
	return len(q.expected) > 0 || q.labels != nil || q.members != nil
}

// A replacement receipt only reports actual writes, never inferred successes
// for retained IDs. An add must be in the final list and a removal outside it.
func (q relationRequest) matchesReplacement(row relationID) bool {
	if row.Action != "add" && row.Action != "remove" || (row.MemberID == "") == (row.LabelID == "") {
		return false
	}
	ids, id := q.members, row.MemberID
	if row.LabelID != "" {
		ids, id = q.labels, row.LabelID
	}
	return ids != nil && threadReadID(id) && slices.Contains(*ids, id) == (row.Action == "add")
}

func (q relationRequest) addConfirmed(out map[string]any, saved []relationResult, component string) bool {
	if saved == nil || len(saved) < len(q.expected) {
		return false
	}
	var team any
	if q.team != "" {
		team = q.team
	}
	rows := make([]map[string]any, 0, len(saved))
	seen := make(map[relationID]bool, len(saved))
	success := true
	matched := 0
	for _, v := range saved {
		if q.expected[v.relationID] {
			matched++
		} else if !q.matchesReplacement(v.relationID) {
			return false
		}
		if v.Status == nil || seen[v.relationID] {
			return false
		}
		seen[v.relationID] = true
		status := *v.Status
		expected := 200
		if v.Action == "add" {
			expected = 201
		}
		if status != expected && (status != 0 || v.LabelID == "") {
			return false
		}
		row := map[string]any{"component_id": component, "team_id": team, "workspace_id": q.workspace, "action": v.Action, "success": true}
		if status != 0 {
			row["status_code"], row["data"] = status, status
		}
		if v.MemberID != "" {
			row["member_id"] = v.MemberID
			if v.Action == "add" {
				row["message"] = "참여자 추가 요청을 처리했습니다."
			} else {
				row["message"] = "참여자 제거 요청을 처리했습니다."
			}
		} else {
			row["label_id"], row["changed"] = v.LabelID, status != 0
			switch {
			case status == 0 && v.Action == "remove":
				row["success"], row["error"] = false, "연결되지 않은 라벨입니다."
				success = false
			case status == 0:
				row["message"] = "이미 연결된 라벨입니다."
			case v.Action == "add":
				row["message"] = "라벨을 추가했습니다."
			default:
				row["message"] = "라벨을 제거했습니다."
			}
		}
		rows = append(rows, row)
	}
	if matched != len(q.expected) {
		return false
	}
	out["component_id"], out["team_id"], out["workspace_id"] = component, team, q.workspace
	out["results"], out["atomic"], out["success"] = rows, true, success
	return true
}
