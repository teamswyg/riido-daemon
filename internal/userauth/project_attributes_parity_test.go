package userauth

import (
	"strconv"
	"testing"
)

func TestProjectParityInputs(t *testing.T) {
	for _, op := range []string{"project.create", "milestone.create"} {
		for _, v := range []any{nil, 0, 15, -2147483648, 2147483647} {
			if !ValidCLIAttributes(op, map[string]any{"boardOrder": v}) {
				t.Errorf("%s rejected %v", op, v)
			}
		}
		for _, v := range []any{"1", true, 0.1, 2147483648, -2147483649} {
			if ValidCLIAttributes(op, map[string]any{"boardOrder": v}) {
				t.Errorf("%s accepted %v", op, v)
			}
		}
	}
	ids := make([]any, 257)
	for i := range ids {
		ids[i] = "member-" + strconv.Itoa(i)
	}
	q := map[string]any{"templateParticipantPreset": nil, "templateParticipantIds": ids}
	if !ValidCLIAttributes("milestone.update", q) || ValidCLIAttributes("project.update", q) {
		t.Fatal("invalid participant limit")
	}
	ids[1] = ids[0]
	if ValidCLIAttributes("milestone.update", q) {
		t.Fatal("duplicate accepted")
	}
}
