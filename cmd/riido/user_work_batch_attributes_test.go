package main

import (
	"strings"
	"testing"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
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
