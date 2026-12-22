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

func TestWorkOptionsProjectUpdatedAt(t *testing.T) {
	const version = "2026-12-12T06:05:04.123456Z"
	h := newContextHarness(t, nil)
	svc := commentService(t, func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Query     string
			Variables map[string]any
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || !strings.Contains(body.Query, "id name updatedAt") || body.Variables["kind"] != "projects" {
			t.Fatal(body, err)
		}
		fmt.Fprintf(w, `{"data":{"getCLIWorkOptions":{"workspaceId":"w1","kind":"projects","page":1,"items":[{"id":"p1","name":"프로젝트","isArchived":true,"updatedAt":"%s"}]}}}`, version)
	})
	h.io.userSession = func(contextcli.Args) (*standalonecli.Service, error) { return svc, nil }
	if err := runWork(h.io, []string{"options", "projects", "--workspace", "w1", "--with-updated-at"}); err != nil || h.stdout.String() != "p1  프로젝트  (보관됨)  "+version+"\n" {
		t.Fatal(err, h.stdout.String(), h.stderr.String())
	}
}

func TestWorkOptionScopeGuidance(t *testing.T) {
	for _, tc := range []struct {
		args []string
		hint string
	}{
		{[]string{"projects", "--team-id", "t1"}, "--team-id를 빼고"},
		{[]string{"milestones", "--team-id", "t1"}, "--team-id를 빼고"},
		{[]string{"teams", "--with-updated-at"}, "projects와 milestones"},
		{[]string{"labels"}, "work options teams"},
	} {
		h := newContextHarness(t, nil)
		args := append([]string{"options", "--workspace", "w1", "--json"}, tc.args...)
		if err := runWork(h.io, args); err == nil || !strings.Contains(h.stdout.String(), tc.hint) {
			t.Errorf("%v: %s %v", tc.args, h.stdout, err)
		}
	}
}

func TestWorkDiscoveryHelp(t *testing.T) {
	for _, tc := range []struct{ command, hint string }{
		{"options", "<teams|project-teams|projects|milestones> --workspace"},
		{"options", "<members|statuses|labels|priorities|estimates|task-templates> --workspace <ID> --team-id"},
		{"options", "work list --archived"},
		{"delete", "터미널 대기가 끝난 뒤에도"},
	} {
		h := newContextHarness(t, nil)
		if err := runWork(h.io, []string{tc.command, "--help"}); err != nil || !strings.Contains(h.stderr.String(), tc.hint) {
			t.Errorf("%s help missing %q (%v)", tc.command, tc.hint, err)
		}
	}
}

func TestFullWorkspaceTeamDoesNotRequireMembership(t *testing.T) {
	h := newContextHarness(t, nil)
	svc := commentService(t, func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Variables map[string]any }
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Variables["kind"] != "teams" {
			t.Error("must use the authorized workspace directory instead of a member-only request")
			http.Error(w, "denied", http.StatusForbidden)
			return
		}
		fmt.Fprint(w, `{"data":{"getCLIWorkOptions":{"workspaceId":"w1","kind":"teams","page":1,"items":[{"id":"t2","name":"Public","details":{"isMyTeam":false,"members":[{"id":"m2","workspaceProfile":{"nickname":"Read only"}}]}}]}}}`)
	})
	h.io.userSession = func(contextcli.Args) (*standalonecli.Service, error) { return svc, nil }
	if err := runWork(h.io, []string{"options", "teams", "--workspace", "w1", "--view", "full", "--include-members", "--json"}); err != nil || !strings.Contains(h.stdout.String(), "Read only") {
		t.Fatal("public team directory", err)
	}
}

func TestFullLabelGroupsWithoutItems(t *testing.T) {
	h := newContextHarness(t, nil)
	svc := commentService(t, func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Query string }
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || !strings.Contains(body.Query, "labelGroups") {
			t.Error("group metadata must not depend on a label row")
		}
		fmt.Fprint(w, `{"data":{"getCLIWorkOptions":{"workspaceId":"w1","teamId":"t1","kind":"labels","page":1,"items":[],"labelGroups":[{"id":"g1","groupName":"Future","labelIds":[]}]}}}`)
	})
	h.io.userSession = func(contextcli.Args) (*standalonecli.Service, error) { return svc, nil }
	if err := runWork(h.io, []string{"options", "labels", "--workspace", "w1", "--team-id", "t1", "--view", "full", "--json"}); err != nil || !strings.Contains(h.stdout.String(), "Future") {
		t.Fatal("empty group", err)
	}
}
