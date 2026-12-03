package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/standalonecli"
)

func TestWorkOptionsRetainsDuplicateNamesAndPrintsIDs(t *testing.T) {
	h := newContextHarness(t, nil)
	svc := commentService(t, func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Variables map[string]any }
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if v := body.Variables; v["kind"] != "statuses" || v["teamId"] != "t1" || v["workspaceId"] != "w1" || v["limit"] != float64(20) || v["page"] != float64(1) {
			t.Fatalf("variables %v", v)
		}
		fmt.Fprint(w, `{"data":{"getCLIWorkOptions":{"workspaceId":"w1","teamId":"t1","kind":"statuses","page":1,"items":[{"id":"s1","name":"진행 중"},{"id":"s2","name":"진행 중"}],"nextPage":null}}}`)
	})
	h.io.userSession = func(contextcli.Args) (*standalonecli.Service, error) { return svc, nil }
	if err := runWork(h.io, []string{"options", "statuses", "--workspace", "w1", "--team-id", "t1"}); err != nil || h.stdout.String() != "s1  진행 중\ns2  진행 중\n" {
		t.Fatalf("%q %v", h.stdout.String(), err)
	}
}
