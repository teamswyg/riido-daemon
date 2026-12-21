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
