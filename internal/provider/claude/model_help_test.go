package claude

import "testing"

func TestModelAliasesDoNotClaimAStaleVersion(t *testing.T) {
	for _, row := range []struct{ id, label string }{{"opus", "Opus"}, {"sonnet", "Sonnet"}, {"haiku", "Haiku"}, {"fable", "Fable"}} {
		if got := ModelLabel(row.id); got != row.label {
			t.Errorf("%s label = %q, want unversioned %q without native model evidence", row.id, got, row.label)
		}
	}
}
