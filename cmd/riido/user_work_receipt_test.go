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

func TestWorkReceiptRecoveryIsReadOnly(t *testing.T) {
	for _, tc := range []struct {
		data, want string
		fail       bool
	}{
		{`{"getCLIWorkReceipt":"work-one"}`, "work-one", false},
		{`{"getCLIWorkReceipt":null}`, "저장 기록", false},
		{`{}`, "", true},
	} {
		h := newContextHarness(t, nil)
		svc := commentService(t, func(w http.ResponseWriter, r *http.Request) {
			var body struct {
				Query     string
				Variables map[string]string
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || !strings.HasPrefix(body.Query, "query CLIWorkReceipt(") || body.Variables["key"] != "my-key" || body.Variables["team"] != "team-one" || body.Variables["ws"] != "ws" {
				t.Fatal(body)
			}
			fmt.Fprintf(w, `{"data":%s}`, tc.data)
		})
		h.io.userSession = func(contextcli.Args) (*standalonecli.Service, error) { return svc, nil }
		err := runWork(h.io, strings.Fields("receipt --workspace ws --team-id team-one --idempotency-key my-key"))
		if (err != nil) != tc.fail || !strings.Contains(h.stdout.String(), tc.want) {
			t.Fatal(err, h.stdout.String())
		}
	}
}

func TestResumedTeamPageRejectsDuplicateOrSkippedBoundary(t *testing.T) {
	prefix := "work-list.v1." + strings.Repeat("A", 43) + "."
	for _, tc := range []struct {
		id, after string
		fail      bool
	}{{"b", "b", false}, {"a", "b", true}, {"b", "c", true}} {
		h := newContextHarness(t, nil)
		svc := commentService(t, func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprintf(w, `{"data":{"getCLIWorkList":{"workspaceId":"ws","teamId":"team","items":[{"id":"%s","key":"RD-22","title":"task","componentType":"task"}],"nextCursor":"%s"}}}`, tc.id, prefix+tc.after)
		})
		h.io.userSession = func(contextcli.Args) (*standalonecli.Service, error) { return svc, nil }
		err := runWork(h.io, strings.Fields("list --workspace ws --team-id team --limit 1 --cursor "+prefix+"a"))
		if (err != nil) != tc.fail {
			t.Fatal(tc, err)
		}
	}
}
