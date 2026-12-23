package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/standalonecli"
)

func TestDirectorySummaryJSON(t *testing.T) {
	for _, tc := range []struct {
		args    []string
		payload string
		match   []string
	}{
		{[]string{"teams"}, `{"kind":"teams","sourceCount":32,"items":[{"id":"t","name":"team","memberCount":3,"activeMemberCount":1}]}`, []string{`"teams":32`, `"memberCount":3`, `"activeMemberCount":1`}},
		{[]string{"labels", "--view", "full", "--team-id", "t"}, `{"kind":"labels","teamId":"t","sourceCount":2,"items":[{"id":"a","name":"x"}],"labelRows":[{"type":"label","label":{"id":"a","labelName":"x"}},{"type":"labelGroup","labelGroup":{"id":"g","labels":[]}}]}`, []string{`"labels":2`, `"type":"label"`, `"label":{"id":"a"`, `"type":"labelGroup"`}},
	} {
		h := newContextHarness(t, nil)
		svc := commentService(t, func(w http.ResponseWriter, r *http.Request) {
			var b struct{ Query string }
			_ = json.NewDecoder(r.Body).Decode(&b)
			if !strings.Contains(b.Query, "sourceCount") {
				t.Error(b.Query)
			}
			fmt.Fprint(w, `{"data":{"getCLIWorkOptions":{"workspaceId":"ws","page":1,`+tc.payload[1:]+`}}`)
		})
		h.io.userSession = func(contextcli.Args) (*standalonecli.Service, error) { return svc, nil }
		if err := runWork(h.io, append([]string{"options", "--workspace", "ws", "--json"}, tc.args...)); err != nil {
			t.Error(err)
		}
		var out any
		_ = json.Unmarshal(h.stdout.Bytes(), &out)
		buf, _ := json.Marshal(out)
		for _, k := range tc.match {
			if !strings.Contains(string(buf), k) {
				t.Errorf("want %s in %s", k, buf)
			}
		}
	}
}
