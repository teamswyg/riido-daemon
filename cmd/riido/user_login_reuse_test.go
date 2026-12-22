package main

import (
	"encoding/json"
	"testing"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/standalonecli"
)

func TestBrowserLoginKeepsVerifiedSessionUntilExplicitReauth(t *testing.T) {
	h := newContextHarness(t, nil)
	originSettings(t, h, "browser")
	store := &cliMemoryStore{}
	service, queries, opened := testUserService(t, store)
	h.io.userSession = func(contextcli.Args) (*standalonecli.Service, error) { return service, nil }
	var first string
	for i, args := range [][]string{{"login", "--browser", "--json"}, {"login", "--json"}, {"login", "--browser", "--json"}, {"login", "--browser", "--reauth", "--json"}} {
		h.stdout.Reset()
		if err := runAuth(h.io, args); err != nil {
			t.Fatal(err)
		}
		var envelope struct {
			Data struct {
				Reused        bool `json:"reused"`
				Authenticated bool `json:"authenticated"`
			}
		}
		if err := json.Unmarshal(h.stdout.Bytes(), &envelope); err != nil || !envelope.Data.Authenticated {
			t.Fatal("expected verified identity", err)
		}
		if i == 0 {
			first = store.credential.SessionID
		}
		if i == 1 || i == 2 {
			if *opened != 1 || store.confirmCalls != 1 || store.credential.SessionID != first || *queries != i+1 || !envelope.Data.Reused {
				t.Fatalf("login %d: browser=%d confirmations=%d account reads=%d reused=%v", i, *opened, store.confirmCalls, *queries, envelope.Data.Reused)
			}
		} else if envelope.Data.Reused {
			t.Fatal("fresh login marked reused")
		}
	}
	if *opened != 2 || store.confirmCalls != 2 || store.credential.SessionID == first {
		t.Fatal("explicit replacement must use normal interactive login")
	}
}
