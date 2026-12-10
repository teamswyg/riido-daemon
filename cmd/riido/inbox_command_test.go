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

func TestInboxUsesPersonalSessionAndValidatesBeforeLogin(t *testing.T) {
	calls := 0
	svc := commentService(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		var op struct {
			Query     string
			Variables map[string]any
		}
		if json.NewDecoder(r.Body).Decode(&op) != nil || !strings.Contains(op.Query, "getCLIInbox(") || r.Header.Get("Authorization") != "Bearer fixture-access" || op.Variables["workspace"] != "ws" || op.Variables["mentions"] != true || op.Variables["unread"] != true || op.Variables["page"] != float64(2) {
			t.Error("unexpected inbox request", op)
		}
		fmt.Fprint(w, `{"data":{"getCLIInbox":{"items":[{"id":"notice-a","createdAt":"time","category":"comment","event":"mentioned","isRead":false,"workTitle":"QA","workPath":"/ws/teams/RD/tasks/task-a"}],"nextPage":null}}}`)
	})
	h := newContextHarness(t, nil)
	h.io.userSession = func(contextcli.Args) (*standalonecli.Service, error) { return svc, nil }
	if e := runInbox(h.io, strings.Fields("mentions --workspace ws --unread --page 2 --json")); e != nil || !strings.Contains(h.stdout.String(), "notice-a") || calls != 1 {
		t.Fatal(e, h.stderr.String(), calls)
	}
	for _, argv := range []string{"read --workspace ws", "list --workspace ws --page 0", "read ../foo --workspace ws"} {
		if e := runInbox(h.io, strings.Fields(argv)); e == nil || calls != 1 {
			t.Fatal(argv, e, calls)
		}
	}
	a := newContextHarness(t, map[string]string{contextcli.EnvRunToken: "test-run"})
	a.io.userSession = func(contextcli.Args) (*standalonecli.Service, error) {
		t.Fatal("agent attempted personal login")
		return nil, nil
	}
	if e := runInbox(a.io, strings.Fields("list --workspace ws")); e == nil {
		t.Fatal("agent accepted personal inbox")
	}
}
