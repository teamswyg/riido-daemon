package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/standalonecli"
)

func TestTeamWorkListReadsOnePageForTheSelectedUserAndFilters(t *testing.T) {
	for _, sub := range []string{"list", "mine"} {
		t.Run(sub, func(t *testing.T) {
			h := newContextHarness(t, nil)
			calls := 0
			svc := commentService(t, func(w http.ResponseWriter, r *http.Request) {
				calls++
				var body struct{ Variables map[string]any }
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Fatal(err)
				}
				v := body.Variables
				if v["teamId"] != "team-one" || v["workspaceId"] != "workspace-one" || v["mine"] != (sub == "mine") || v["labelId"] != "label-one" || v["statusId"] != "status-one" || v["memberId"] != "member-one" || v["limit"] != float64(1) {
					t.Fatalf("unexpected variables %v", v)
				}
				fmt.Fprint(w, `{"data":{"getCLIWorkList":{"workspaceId":"workspace-one","teamId":"team-one","items":[{"id":"work-one","key":"RD-22","title":"테스트","componentType":"task","statusId":"status-one","statusName":"진행 중"}],"nextCursor":null}}}`)
			})
			h.io.userSession = func(contextcli.Args) (*standalonecli.Service, error) { return svc, nil }
			err := runWork(h.io, []string{sub, "--workspace", "workspace-one", "--team-id", "team-one", "--status-id", "status-one", "--member-id", "member-one", "--label-id", "label-one", "--limit", "1"})
			if err != nil || calls != 1 || h.stdout.String() != "RD-22  테스트\n" {
				t.Fatalf("%q, %d calls, err %v", h.stdout.String(), calls, err)
			}
		})
	}
}
