package main

import (
	"strings"
	"testing"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/standalonecli"
)

func TestBatchAttributes(t *testing.T) {
	for _, tc := range []struct {
		args string
		ok   bool
	}{
		{"update --add-member Kim --remove-label blue --priority-id p --priority-score 0", true},
		{"update --member-ids a,b --label-ids red,green", true},
		{"update --member-ids a,b --add-member Kim", false},
		{"update --label-ids a,a", false},
		{"update --add-member a --remove-member a", false},
		{"update --priority-id p", false},
		{"update --priority-score 2", false},
		{"update --priority-id p --priority-score NaN", false},
		{"update --priority-id p --priority-score 6", false},
		{"update", false},
		{"done --add-member a", false},
	} {
		t.Run(tc.args, func(t *testing.T) {
			raw := strings.Fields(tc.args + " --workspace ws --team-id tm --targets RD-10,RD-11 --dry-run --idempotency-key test-batch")
			a, err := contextcli.ParseArgs(raw, batchArgSpec())
			if err != nil {
				t.Fatal(err)
			}
			_, ok := parseWorkBatch(a)
			if ok != tc.ok {
				t.Fatalf("valid=%v", ok)
			}
		})
	}
}

func TestBatchRepeatedSelections(t *testing.T) {
	for _, tc := range []struct {
		flags string
		valid bool
	}{
		{"--add-member a --add-member b --remove-label c --remove-label d --priority-id p --priority-score 4", true},
		{"--add-member a --add-member b --remove-member a", false},
		{"--add-label a --add-label a", false},
		{"--remove-member id: --remove-member b", false},
		{"--remove-label a --remove-label b --label-ids c", false},
		{"--label-ids a --label-ids b", false},
		{"--member-ids a --member-ids b", false},
	} {
		t.Run(tc.flags, func(t *testing.T) {
			raw := strings.Fields("update --workspace ws --team-id tm --targets RD-10,RD-11 --dry-run --idempotency-key test-batch " + tc.flags)
			a, e := contextcli.ParseArgs(raw, batchArgSpec())
			if e != nil {
				if tc.valid {
					t.Fatal(e)
				}
				return
			}
			q, ok := parseWorkBatch(a)
			if ok != tc.valid {
				t.Fatalf("valid=%v", ok)
			}
			if ok && (len(a.Repeated["--add-member"]) != 2 || len(a.Repeated["--remove-label"]) != 2 || q.Changes.PriorityID == nil) {
				t.Fatal("missing selection")
			}
		})
	}
}

func TestBatchSelectionErrorIsUsage(t *testing.T) {
	for _, kind := range []string{"members", "labels"} {
		h := newContextHarness(t, nil)
		args, err := contextcli.ParseArgs(strings.Fields("update --workspace ws --team-id tm --json"), batchArgSpec())
		if err != nil {
			t.Fatal(err)
		}
		e := h.io.batchFailure("test", args, standalonecli.WorkBatchResult{}, &standalonecli.WorkOptionError{Kind: kind})
		out := h.stdout.String()
		if e == nil || !strings.Contains(out, "USAGE") || !strings.Contains(out, "work options "+kind+" --workspace ws --team-id tm") || strings.Contains(out, "UNAVAILABLE") {
			t.Fatal(e, out)
		}
	}
}
