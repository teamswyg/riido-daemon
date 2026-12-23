package userauth

import (
	"slices"
	"testing"
)

func TestTaskTemplateSettingsApprovals(t *testing.T) {
	for raw, want := range map[string][]string{
		`{"dueOffsetDays":null}`: {WorkDatesScope},
		`{"templateParticipantPreset":null,"templateParticipantIds":[]}`:                                        {WorkManageScope},
		`{"dueOffsetDays":0,"templateParticipantPreset":"project_creator","templateParticipantIds":["member"]}`: {WorkManageScope, WorkDatesScope},
	} {
		attrs, ok := ParseCLIAttributes("work.update", raw)
		if !ok {
			t.Fatalf("invalid attributes %s", raw)
		}
		change := WorkChange{Action: "UPDATE", WorkFields: WorkFields{Attributes: &attrs}}
		if got := change.Scopes(); !slices.Equal(got, want) {
			t.Fatalf("approval scopes for %s: %v", raw, got)
		}
	}
}
