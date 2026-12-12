package main

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/teamswyg/riido-daemon/internal/clicompletion"
)

func TestCompletionOffersIndividualChangeFlags(t *testing.T) {
	catalog := completionCatalog()
	for path, flags := range map[string][]string{
		"work update":            {"--clear-estimate", "--dry-run"},
		"backlog section-delete": {"--include-items", "--dry-run"},
		"document edit":          {"--clear", "--dry-run", "--confirm"},
		"document restore":       {"--dry-run", "--confirm"},
		"resource delete":        {"--confirm", "--status"},
	} {
		for _, flag := range flags {
			words := append(strings.Fields(path), flag)
			if got := clicompletion.Candidates(catalog, words); !slices.Equal(got, []string{flag}) {
				t.Errorf("%s %s suggested %q", path, flag, got)
			}
			if got := clicompletion.Candidates(catalog, append(words, "--")); slices.Contains(got, flag) {
				t.Errorf("%s suggested an already supplied %s", path, flag)
			}
		}
	}
}

// Check literal command lines only. Never expand a user's variables, source
// setup commands, or execute examples that could open a browser or write data.
func TestQuickstartCommandExamples(t *testing.T) {
	raw, err := os.ReadFile("../../docs/readme/cli-quickstart-ko.riido.json")
	if err != nil {
		t.Fatal(err)
	}
	var page struct {
		Blocks []struct{ Kind, Code string }
	}
	if err := json.Unmarshal(raw, &page); err != nil {
		t.Fatal(err)
	}
	catalog := completionCatalog()
	checked := 0
	for _, block := range page.Blocks {
		if block.Kind != "code" {
			continue
		}
		for line := range strings.SplitSeq(block.Code, "\n") {
			line = strings.TrimSpace(line)
			line = strings.Replace(line, "riido-staging ", "riido ", 1)
			if !strings.HasPrefix(line, "riido ") || line == "riido --version" {
				continue
			}
			checkQuickstartCommand(t, catalog, line)
			checked++
		}
	}
	if checked == 0 {
		t.Fatal("no CLI examples found in quickstart")
	}
}

func checkQuickstartCommand(t *testing.T, catalog []clicompletion.Command, line string) {
	t.Helper()
	args := clicompletion.ShellWords(line)
	var path []string
	for _, cmd := range catalog {
		words := strings.Fields(cmd.Path)
		if len(words) > len(path) && len(args) >= len(words) && slices.Equal(words, args[:len(words)]) {
			path = words
		}
	}
	if len(path) == 0 {
		t.Errorf("unknown CLI example: %s", line)
		return
	}
	options := clicompletion.Candidates(catalog, append(path, "--"))
	for _, arg := range args[len(path):] {
		if arg == "--" {
			break
		}
		flag, _, _ := strings.Cut(arg, "=")
		if strings.HasPrefix(flag, "--") && !slices.Contains(options, flag) {
			t.Errorf("missing completion for %s in %s", flag, line)
		}
	}
}
