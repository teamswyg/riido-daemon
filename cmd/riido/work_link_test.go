package main

import (
	"strings"
	"testing"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
)

func TestPublicWorkLinks(t *testing.T) {
	a := contextcli.Args{Options: contextcli.Options{Profile: "staging", APIOrigin: "https://monolith.api.riido.io"}}
	for _, v := range []struct{ kind, key, want string }{
		{"subtask", "NH-483", "teams/NH/tasks/work-one"}, {"task", "NH-483", "teams/NH/tasks/work-one"}, {"project", "", "projects/work-one"}, {"milestone", "", "milestones/work-one"},
	} {
		got := componentLink(a, "workspace-one", v.kind, "work-one", v.key)
		if got != "https://staging.v2.app.riido.io/workspace-one/"+v.want {
			t.Fatal(got)
		}
	}
	for _, v := range []string{"", "team", "../key-5", "team-nosuffix", "https://example.test-11"} {
		if componentLink(a, "workspace-one", "task", "work-one", v) != "" {
			t.Error(v)
		}
	}
	if componentLink(a, "workspace-one", "task", "work-one?x=1", "NH-1") != "" {
		t.Fatal("malformed ID")
	}
	a.Profile = "production"
	a.APIOrigin = "https://monolith.riido.io"
	if !strings.HasPrefix(componentLink(a, "workspace-one", "task", "work-one", "NH-1"), "https://app.riido.io/") {
		t.Fatal("production")
	}
	a.APIOrigin = "https://example.test"
	if componentLink(a, "workspace-one", "task", "work-one", "NH-1") != "" {
		t.Fatal("custom server")
	}
}
