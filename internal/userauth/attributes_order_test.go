package userauth

import (
	"encoding/json"
	"testing"
)

func TestPlanAttributesComponentOrder(t *testing.T) {
	for _, operation := range []string{"project.update", "milestone.update"} {
		for _, index := range []any{float64(0), float64(2), json.Number("3"), 1} {
			if !ValidCLIAttributes(operation, map[string]any{"componentOrder": index}) {
				t.Errorf("%s denied order %v", operation, index)
			}
		}
		for _, v := range []any{nil, "1", false, -1, 1.5, float64(1 << 31), []any{}, json.Number("1.5")} {
			if ValidCLIAttributes(operation, map[string]any{"componentOrder": v}) {
				t.Errorf("%s accepted invalid order %#v", operation, v)
			}
		}
	}
	for _, operation := range []string{"project.create", "milestone.create", "backlog.update", "intake.update"} {
		if ValidCLIAttributes(operation, map[string]any{"componentOrder": float64(2)}) {
			t.Errorf("unrelated %s", operation)
		}
	}
}

func TestMilestoneTemplateAttribute(t *testing.T) {
	for _, tc := range []struct {
		op   string
		v    any
		want bool
	}{
		{"milestone.create", true, true},
		{"milestone.create", false, true},
		{"milestone.create", nil, false},
		{"milestone.create", "true", false},
		{"project.create", true, false},
		{"milestone.update", false, false},
	} {
		if ValidCLIAttributes(tc.op, map[string]any{"isTemplate": tc.v}) != tc.want {
			t.Errorf("%s isTemplate=%#v", tc.op, tc.v)
		}
	}
}

func TestPlanTemplateFields(t *testing.T) {
	for _, op := range []string{"project.update", "milestone.update"} {
		if !ValidCLIAttributes(op, map[string]any{"dueOffsetDays": 0, "templateParticipantPreset": "applying_member", "templateParticipantIds": []any{}}) ||
			!ValidCLIAttributes(op, map[string]any{"dueOffsetDays": nil, "templateParticipantPreset": nil, "templateParticipantIds": []any{}}) {
			t.Error(op)
		}
		for _, bad := range []map[string]any{{"templateParticipantPreset": nil}, {"templateParticipantIds": []any{}}, {"templateParticipantIds": nil, "templateParticipantPreset": nil}, {"dueOffsetDays": 1000}, {"dueOffsetDays": 1.5}} {
			if ValidCLIAttributes(op, bad) {
				t.Errorf("unexpected %s attributes %v", op, bad)
			}
		}
	}
}
