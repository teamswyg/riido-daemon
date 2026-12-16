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

func TestInboxSubscriptionPersonalRead(t *testing.T) {
	calls := 0
	svc := commentService(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		var op struct {
			Query     string
			Variables map[string]string
		}
		if json.NewDecoder(r.Body).Decode(&op) != nil || !strings.Contains(op.Query, "getCLINotificationSubscription(") || op.Variables["team"] != "team-a" || op.Variables["kind"] != "meeting" || op.Variables["id"] != "meet-a" {
			t.Error(op)
		}
		fmt.Fprint(w, `{"data":{"getCLINotificationSubscription":false}}`)
	})
	h := newContextHarness(t, nil)
	h.io.userSession = func(contextcli.Args) (*standalonecli.Service, error) { return svc, nil }
	if err := runInbox(h.io, strings.Fields("subscription meet-a --kind meeting --workspace ws --team-id team-a --json")); err != nil || calls != 1 {
		t.Fatal(err, h.stderr.String())
	}
	var envelope struct {
		Data struct {
			ID         string
			Subscribed *bool
		}
	}
	if err := json.Unmarshal(h.stdout.Bytes(), &envelope); err != nil || envelope.Data.ID != "meet-a" || envelope.Data.Subscribed == nil || *envelope.Data.Subscribed {
		t.Fatal(err, h.stdout.String())
	}

	for _, args := range []string{"subscribe meet-a --workspace ws", "unsubscribe meet-a --workspace ws --team-id team-a --kind other"} {
		if err := runInbox(h.io, strings.Fields(args)); err == nil || calls != 1 {
			t.Fatal(args, err)
		}
	}
}
