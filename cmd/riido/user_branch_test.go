package main

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/standalonecli"
)

func TestWorkBranchUsesOnlyTheRequestedRoot(t *testing.T) {
	for _, tt := range []struct {
		name, root, value, want string
		ok                      bool
	}{
		{"valid", "work-one", `"RIID-1-한글"`, "RIID-1-한글\n", true},
		{"missing", "work-one", "null", "", false},
		{"control", "work-one", `"branch\nother"`, "", false},
		{"other root", "elsewhere", `"other"`, "", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			h := newContextHarness(t, nil)
			calls := 0
			service := commentService(t, func(w http.ResponseWriter, r *http.Request) {
				calls++
				fmt.Fprintf(w, `{"data":{"getComponentReadScope":{"rootId":%q,"teamId":"team-one","works":[{"id":"work-two","kind":"component","summary":{"id":"work-two","branchName":"other"}},{"id":"work-one","kind":"component","summary":{"id":"work-one","branchName":%s}}]}}}`, tt.root, tt.value)
			})
			h.io.userSession = func(contextcli.Args) (*standalonecli.Service, error) { return service, nil }
			err := runWork(h.io, []string{"branch", "work-one", "--team-id", "team-one", "--locator-version", "1"})
			if (err == nil) != tt.ok || h.stdout.String() != tt.want || calls != 1 {
				t.Fatalf("output=%q calls=%d err=%v", h.stdout.String(), calls, err)
			}
		})
	}
}
