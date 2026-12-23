package userapi

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestParityReadFields(t *testing.T) {
	for _, test := range []struct {
		v            any
		input, field string
	}{
		{&Work{}, `{"description":""}`, `"description":""`},
		{&WorkV2{}, `{"ownerTeamId":null,"description":""}`, `"description":""`},
		{&AgentPage{}, `{"next_cursor":""}`, `"next_cursor":""`},
		{&AgentDetail{}, `{"cursor":"0"}`, `"cursor":"0"`},
		{&Comment{}, `{"reactions":[]}`, `"reactions":[]`},
		{&ThreadMessage{}, `{"reactions":[]}`, `"reactions":[]`},
		{&ThreadShow{}, `{"next_cursor":""}`, `"next_cursor":""`},
		{&ReadScopeCommentPageV2{}, `{"teamId":null,"total":0}`, `"total":0`},
	} {
		if err := json.Unmarshal([]byte(test.input), test.v); err != nil {
			t.Fatal(err)
		}
		b, err := json.Marshal(test.v)
		if err != nil || !strings.Contains(string(b), test.field) {
			t.Errorf("%T loses %s", test.v, test.field)
		}
	}
	for _, v := range []any{Work{}, Comment{}, ThreadMessage{}, ReadScopeCommentPage{}} {
		b, _ := json.Marshal(v)
		for _, key := range []string{`"description":`, `"reactions":`, `"total":`} {
			if strings.Contains(string(b), key) {
				t.Errorf("%T fabricated %s", v, key)
			}
		}
	}
	for _, q := range []string{readScopeQuery, readScopeV2Query} {
		for _, key := range []string{"document{id tiptapDocumentId}", "total "} {
			if !strings.Contains(q, key) {
				t.Error("missing selection", key)
			}
		}
	}
}
