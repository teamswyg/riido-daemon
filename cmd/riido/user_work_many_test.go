package main

import (
	"encoding/json"
	"fmt"
	"testing"
)

func TestWorkUpdateManySelections(t *testing.T) {
	for _, flag := range []string{"--add-label", "--remove-member", "--add-member", "--remove-label"} {
		t.Run(flag, func(t *testing.T) {
			args := []string{"update", "RD-22", "--workspace", "ws", "--team-id", "tm", "--dry-run", "--json", "--idempotency-key", "long-plan"}
			for i := 0; i < 26; i++ {
				args = append(args, flag, fmt.Sprintf("id:item-%d", i))
			}
			var first []workEditStep
			for attempt := 0; attempt < 2; attempt++ {
				h := newContextHarness(t, nil)
				if err := runWork(h.io, args); err != nil {
					t.Fatal(err, h.stdout.String())
				}
				var reply struct {
					Data struct{ Steps []workEditStep }
				}
				if err := json.Unmarshal(h.stdout.Bytes(), &reply); err != nil || len(reply.Data.Steps) != 26 {
					t.Fatal("expected 26 changes", err)
				}
				seen := map[string]bool{}
				for i, s := range reply.Data.Steps {
					if s.Key == "" || seen[s.Key] || (first != nil && s.Key != first[i].Key) {
						t.Fatal("invalid retry key", i)
					}
					seen[s.Key] = true
				}
				first = reply.Data.Steps
			}
			h := newContextHarness(t, nil)
			if runWork(h.io, append(args, flag, "id:item-0")) == nil {
				t.Fatal("accepted duplicate at end of plan")
			}
		})
	}
}
