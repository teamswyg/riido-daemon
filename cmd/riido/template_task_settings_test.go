package main

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestTaskTemplateSettingsPreview(t *testing.T) {
	for _, raw := range []string{`{"dueOffsetDays":0}`, `{"dueOffsetDays":999}`, `{"dueOffsetDays":null,"templateParticipantPreset":null,"templateParticipantIds":[]}`, `{"templateParticipantPreset":"applying_member","templateParticipantIds":["m"]}`} {
		h := newContextHarness(t, nil)
		if e := runWork(h.io, []string{"update", "RD-22", "--workspace", "ws", "--team-id", "team", "--attributes", raw, "--dry-run", "--json"}); e != nil {
			t.Fatalf("preview failed %s %v %s", raw, e, h.stdout.String())
		}
		var got struct {
			Data struct {
				Changes struct{ Attributes map[string]any }
			}
		}
		var want map[string]any
		if json.Unmarshal(h.stdout.Bytes(), &got) != nil || json.Unmarshal([]byte(raw), &want) != nil || !reflect.DeepEqual(got.Data.Changes.Attributes, want) {
			t.Fatalf("missing fields %s", h.stdout.String())
		}
	}
}

func TestTaskTemplateSettingsInvalid(t *testing.T) {
	for _, raw := range []string{`{}`, `null`, `{"dueOffsetDays":-1}`, `{"dueOffsetDays":1000}`, `{"dueOffsetDays":0.5}`, `{"templateParticipantPreset":"project_creator"}`, `{"templateParticipantIds":[]}`, `{"templateParticipantPreset":null,"templateParticipantIds":["m","m"]}`, `{"teamIds":[]}`} {
		h := newContextHarness(t, nil)
		if e := runWork(h.io, []string{"update", "RD-22", "--workspace", "ws", "--team-id", "team", "--attributes", raw, "--dry-run", "--json"}); e == nil {
			t.Errorf("accepted %s", raw)
		}
	}
}
