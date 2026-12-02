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

func TestUserWorkURLRead(t *testing.T) {
	for _, tc := range []struct {
		command     []string
		route, kind string
	}{
		{[]string{"work", "get"}, "projects", "project"},
		{[]string{"context", "get", "--work"}, "milestones", "milestone"},
		{[]string{"work", "get"}, "teams/SC/tasks", "task"},
		{[]string{"work", "comments"}, "teams/SC/tasks", "task"},
		{[]string{"resource", "list", "--work"}, "teams/NAVIGATION/tasks", "subtask"},
		{[]string{"meeting", "list", "--work"}, "teams/SC/tasks", "task"},
	} {
		t.Run(tc.route+strings.Join(tc.command, "-"), func(t *testing.T) {
			var calls int
			service := commentService(t, func(w http.ResponseWriter, r *http.Request) {
				calls++
				var query struct {
					Query     string
					Variables map[string]any
				}
				if json.NewDecoder(r.Body).Decode(&query) != nil {
					t.Fatal("invalid JSON")
				}
				if calls == 1 {
					if _, ok := query.Variables["teamId"]; ok {
						t.Fatal("the web route label must not be submitted as a team ID")
					}
					if !strings.Contains(query.Query, "resolveCLIWorkReference") || !strings.Contains(query.Query, "locatorVersion:2") || query.Variables["workspaceId"] != "workspace-one" || query.Variables["reference"] != "work-one" {
						t.Fatalf("bad lookup %v", query)
					}
					team, key, number := "null", "null", "null"
					if tc.kind == "task" || tc.kind == "subtask" {
						team, key, number = `"team-one"`, `"SC-12"`, `"12"`
					}
					fmt.Fprintf(w, `{"data":{"resolveCLIWorkReference":{"schemaVersion":"riido-work-reference.v2","workspaceId":"workspace-one","id":"work-one","teamId":%s,"key":%s,"keyNumber":%s,"componentType":%q}}}`, team, key, number, tc.kind)
					return
				}
				w.WriteHeader(http.StatusForbidden)
			})
			h := newContextHarness(t, nil)
			h.io.userSession = func(contextcli.Args) (*standalonecli.Service, error) { return service, nil }
			args := append(append([]string{}, tc.command...), "https://app.riido.io/workspace-one/"+tc.route+"/work-one?view=comments#section", "--profile", "production", "--json")
			err := runKeyCommand(h.io, args)
			if exitCodeOf(t, err) != 4 || calls != 2 {
				t.Fatalf("%d calls, %s", calls, h.stdout.String())
			}
		})
	}
}

func TestUserWorkURLRejectsBeforeCredentials(t *testing.T) {
	const prod = "https://app.riido.io/workspace-one/"
	for _, cmd := range [][]string{
		{"work", "get", prod + "milestones/work-one", "--team-id", "team-one"},
		{"work", "get", prod + "teams/SC/tasks/work-one", "--workspace", "workspace-two"},
		{"work", "get", prod + "teams/SC/tasks/work-one", "--locator-version", "1"},
		{"work", "get", prod + "projects/work-one", "--profile", "staging"},
		{"work", "get", "https://app.riido.io.evil.example/workspace-one/projects/work-one?secret=hidden"},
		{"work", "get", "https://user:password@app.riido.io/workspace-one/projects/work-one"},
		{"work", "get", prod + "teams/SC/tasks/work-one%2Fother"},
		{"work", "get", prod + "teams/SC/meetings/work-one"},
		{"resource", "list", "--work", prod + "milestones/work-one"},
		{"work", "body", prod + "projects/work-one", "--kind", "backlog"},
	} {
		h := newContextHarness(t, nil)
		h.io.userSession = func(contextcli.Args) (*standalonecli.Service, error) { t.Fatal("opened session"); return nil, nil }
		if err := runKeyCommand(h.io, append(cmd, "--json")); exitCodeOf(t, err) != 2 {
			t.Error(cmd, h.stdout.String())
		}
		if strings.Contains(h.stdout.String(), "secret=hidden") || strings.Contains(h.stdout.String(), "password@") {
			t.Error("echoed URL secrets")
		}
	}
}

func TestUserWorkURLChecksResolvedKindAndID(t *testing.T) {
	for _, tc := range []struct {
		route, resolvedID, kind string
		valid                   bool
	}{
		{"projects", "work-one", "project", true},
		{"milestones", "work-one", "project", false},
		{"projects", "work-two", "project", false},
	} {
		calls := 0
		s := commentService(t, func(w http.ResponseWriter, r *http.Request) {
			calls++
			if calls == 1 {
				fmt.Fprintf(w, `{"data":{"resolveCLIWorkReference":{"schemaVersion":"riido-work-reference.v2","workspaceId":"workspace-one","id":%q,"teamId":null,"key":null,"keyNumber":null,"componentType":%q}}}`, tc.resolvedID, tc.kind)
				return
			}
			fmt.Fprint(w, `{"data":{"getComponent":{"schemaVersion":"riido-work-detail.v2","workspaceId":"workspace-one","ownerTeamId":null,"canEdit":true,"id":"work-one","componentType":"project","title":"Example project","componentMembers":[],"componentLabels":[]}}}`)
		})
		h := newContextHarness(t, map[string]string{"RIIDO_CLI_WORKSPACE": "workspace-two", "RIIDO_CLI_TEAM": "team-two"})
		h.io.userSession = func(contextcli.Args) (*standalonecli.Service, error) { return s, nil }
		err := runWork(h.io, []string{"get", "https://staging.v2.app.riido.io/workspace-one/" + tc.route + "/work-one", "--profile", "staging", "--json"})
		if tc.valid {
			if err != nil || calls != 2 || !strings.Contains(h.stdout.String(), "Example project") {
				t.Fatal(err, calls, h.stdout.String())
			}
		} else if err == nil || calls != 1 {
			t.Fatal("mismatched locator returned content", calls)
		}
	}
}
