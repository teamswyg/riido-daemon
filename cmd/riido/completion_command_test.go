package main

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/teamswyg/riido-daemon/internal/clicompletion"
	"github.com/teamswyg/riido-daemon/internal/cliinstallation"
)

func TestCompletionRootHelp(t *testing.T) {
	if err := run([]string{"completion", "--help"}); err != nil {
		t.Fatal(err)
	}
}

func TestCompletionNeverOpensConfigurationOrEnvironment(t *testing.T) {
	for _, shell := range completionShells {
		h := newContextHarness(t, nil)
		h.io.getenv = func(string) string { t.Fatal("completion read environment"); return "" }
		h.io.configDir = func() (string, error) { t.Fatal("completion opened settings"); return "", nil }
		if err := runCompletion(h.io, []string{shell, "--json"}); err != nil {
			t.Fatal(err)
		}
		data := decodeEnvelope(t, h.stdout.Bytes()).Data.(map[string]any)
		if data["shell"] != shell || !strings.Contains(data["script"].(string), "completion __complete") || len(h.daemon.requests) != 0 {
			t.Fatal("wrong script or IPC")
		}
	}
	h := newContextHarness(t, nil)
	h.io.stdin = strings.NewReader("words\x00config\x00list\x00--profile\x00st\x00")
	h.io.getenv = func(string) string { t.Fatal("query read environment"); return "" }
	if err := runCompletion(h.io, []string{"__complete"}); err != nil || h.stdout.String() != "staging\n" || h.stderr.Len() != 0 {
		t.Fatal(err, h.stdout.String(), h.stderr.String())
	}
}

func TestCompletionOpaqueAndSecretInputsAreSilent(t *testing.T) {
	for _, raw := range []string{"words\x00work\x00get\x00--team-id\x00synthetic-secret\x00", "words\x00auth\x00login\x00--token\x00synthetic-secret\x00", "words\x00daemon\x00\x00", "words\x00work\x00search\x00--query\x00--token\x00--format\x00j\x00", "words\x00work\x00search\x00--query\x00--password=synthetic-secret\x00--format\x00j\x00", "malformed synthetic-secret", strings.Repeat("s", clicompletion.MaxInput+1)} {
		h := newContextHarness(t, nil)
		h.io.stdin = strings.NewReader(raw)
		if err := runCompletion(h.io, []string{"__complete"}); err != nil || h.stdout.Len() != 0 || h.stderr.Len() != 0 || len(h.daemon.requests) != 0 {
			t.Fatal("private input returned output")
		}
	}
}

func TestCommentCompletionAfterDryRun(t *testing.T) {
	choices := clicompletion.Candidates(completionCatalog(), []string{"comment", "add", "--dry-run", "--js"})
	if !slices.Contains(choices, "--json") {
		t.Fatal("dry-run consumed the next flag", choices)
	}
}

func TestCompletionPublicCatalogMatchesSSOT(t *testing.T) {
	raw, err := os.ReadFile("../../docs/30-architecture/cli-surface.riido.json")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Groups []struct {
			Name        string
			RootHelp    string `json:"root_help"`
			Subcommands []string
		} `json:"command_groups"`
	}
	if json.Unmarshal(raw, &doc) != nil {
		t.Fatal("invalid manifest")
	}
	roots := clicompletion.Candidates(completionCatalog(), []string{""})
	for _, group := range doc.Groups {
		if slices.Contains(roots, group.Name) != (group.RootHelp == "public") {
			t.Fatal("public root drift", group.Name)
		}
		if group.RootHelp != "public" {
			continue
		}
		children := clicompletion.Candidates(completionCatalog(), []string{group.Name, ""})
		for _, sub := range group.Subcommands {
			unsupportedUser := group.Name == "context" && (sub == "part" || sub == "changes")
			if slices.Contains(children, sub) == unsupportedUser {
				t.Fatal("subcommand drift", group.Name, sub)
			}
		}
	}
}

func TestCompletionDoesNotRecommendUnsupportedUserOptions(t *testing.T) {
	for _, tc := range []struct {
		words  []string
		absent []string
	}{
		{[]string{"auth", "login", "--"}, []string{"--desktop", "--with-token", "--workspace", "--team", "--token"}},
		{[]string{"work", "tree", "--"}, []string{"--page", "--limit", "--cursor", "--budget"}},
		{[]string{"meeting", "list", "--"}, []string{"--cursor", "--budget"}},
		{[]string{"thread", "list", "--"}, []string{"--page", "--budget"}},
		{[]string{"work", "comments", "--"}, []string{"--comment-id"}},
		{[]string{"work", "body", "--"}, []string{"--board-cursor", "--board-limit"}},
		{[]string{"serve", "--"}, []string{"--profile", "--json", "--workspace"}},
	} {
		choices := clicompletion.Candidates(completionCatalog(), tc.words)
		for _, bad := range tc.absent {
			if slices.Contains(choices, bad) {
				t.Fatal(tc.words, bad)
			}
		}
	}
}

func TestCompletionOffersCPWorkKeyScope(t *testing.T) {
	for _, root := range []string{"thread", "agents"} {
		for _, sub := range []string{"list", "show"} {
			choices := clicompletion.Candidates(completionCatalog(), []string{root, sub, "--"})
			for _, flag := range []string{"--work", "--workspace", "--team", "--team-id"} {
				if !slices.Contains(choices, flag) {
					t.Fatal("key scope missing", root, sub, flag)
				}
			}
		}
	}
}

func TestCompletionUsesInstalledChannel(t *testing.T) {
	original := currentInstallChannel
	t.Cleanup(func() { currentInstallChannel = original })
	for _, channel := range []string{"", cliinstallation.ChannelStaging} {
		currentInstallChannel = func() string { return channel }
		command := cliinstallation.CommandName(channel)
		for _, tc := range []struct{ shell, registration string }{
			{"bash", "complete -F _riido_completion riido"},
			{"zsh", "compdef _riido riido"},
			{"fish", "complete --command riido --no-files --arguments '(__riido_complete)'"},
			{"powershell", "Register-ArgumentCompleter -Native -CommandName riido "},
		} {
			t.Run(command+"/"+tc.shell, func(t *testing.T) {
				h := newContextHarness(t, nil)
				h.io.getenv = func(string) string { t.Fatal("read environment"); return "" }
				h.io.configDir = func() (string, error) { t.Fatal("opened settings"); return "", nil }
				if err := runCompletion(h.io, []string{tc.shell}); err != nil {
					t.Fatal(err)
				}
				script := h.stdout.String()
				registration := tc.registration
				if channel == cliinstallation.ChannelStaging {
					registration = strings.ReplaceAll(registration, " riido", " riido-staging")
					registration = strings.ReplaceAll(registration, "_riido", "_riido_staging")
					if strings.Contains(script, " riido ") || strings.Contains(script, " riido\n") {
						t.Fatal("staging still invokes or registers production")
					}
				}
				if !strings.Contains(script, registration) || !strings.Contains(script, command+" completion __complete") {
					t.Fatalf("registration or callback does not target %s:\n%s", command, script)
				}
				h.stdout.Reset()
				if err := runCompletion(h.io, []string{tc.shell, "--json"}); err != nil {
					t.Fatal(err)
				}
				if decodeEnvelope(t, h.stdout.Bytes()).Data.(map[string]any)["script"] != script || len(h.daemon.requests) != 0 {
					t.Fatal("JSON script differs or contacted daemon")
				}
			})
		}
	}
}

func TestThreadReadPaginationCompletion(t *testing.T) {
	for _, sub := range []string{"list", "show"} {
		choices := clicompletion.Candidates(completionCatalog(), []string{"thread", sub, "--"})
		if !slices.Contains(choices, "--limit") || !slices.Contains(choices, "--cursor") {
			t.Fatal(choices)
		}
	}
}
