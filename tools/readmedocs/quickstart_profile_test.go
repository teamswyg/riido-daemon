package main

import (
	"slices"
	"strings"
	"testing"
)

// The staging binary can still inherit a saved or environment-selected
// production profile. Copyable commands that act on a profile must choose it.
func TestQuickstartStagingCommandsSelectProfile(t *testing.T) {
	var guide page
	if err := readJSON("../../docs/readme/cli-quickstart-ko.riido.json", &guide); err != nil {
		t.Fatal(err)
	}

	stagingExamples := false
	check := func(line string) {
		words := strings.Fields(line)
		for i, word := range words {
			if word != "riido-staging" && (word != "riido" || !stagingExamples) {
				continue
			}
			args := words[i+1:]
			if len(args) == 0 || slices.Contains(args, "--help") {
				continue
			}
			switch args[0] {
			case "auth", "config", "work", "thread", "session", "job":
			default:
				continue
			}
			if slices.Contains(args, "--profile=staging") {
				continue
			}
			profile := slices.Index(args, "--profile")
			if profile < 0 || profile+1 >= len(args) || args[profile+1] != "staging" {
				t.Errorf("staging example must select the staging profile: %s", line)
			}
		}
	}
	for _, block := range guide.Blocks {
		if block.Kind == "heading" && block.Text == "개발 빌드 · staging에서 검증 중인 기능" {
			stagingExamples = true
		}
		for line := range strings.SplitSeq(block.Code, "\n") {
			check(line)
		}
		for i, span := range strings.Split(block.Text, "`") {
			if i%2 == 1 {
				check(span)
			}
		}
	}
	if !stagingExamples {
		t.Fatal("staging quickstart section missing")
	}
}
