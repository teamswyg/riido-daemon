package claude

import "testing"

func TestCatalogVersionLabelsUseConcreteProviderIDs(t *testing.T) {
	for _, row := range []struct{ value, resolved, label, want string }{
		{"opus", "claude-opus-5-5", "Opus", "Opus 5.5"},
		{"sonnet", "claude-sonnet-4-6", "Sonnet", "Sonnet 4.6"},
		{"claude-haiku-4-5-20251001", "", "Haiku", "Haiku 4.5"},
		{"claude-3-5-sonnet-20241022", "", "Sonnet", "Sonnet 3.5"},
		{"opus", "us.anthropic.claude-opus-5-5-20260922-v1:0", "Claude Opus", "Opus 5.5"},
		{"sonnet", "claude-sonnet-5-5@20260928", "Sonnet", "Sonnet 5.5"},
		{"opus", "claude-opus-5[1m]", "Opus", "Opus 5"},
		{"fable", "claude-fable-5-2", "Fable 5.2", "Fable 5.2"},
		{"custom", "deployment-123", "Organization deployment", "Organization deployment"},
	} {
		got, err := versionedCatalogLabel(row.value, row.resolved, row.label)
		if err != nil || got != row.want {
			t.Errorf("%+v: got %q, %v", row, got, err)
		}
	}
}

func TestUnknownCLIVersionDoesNotPublishBareAliases(t *testing.T) {
	for _, resolved := range []string{"", "deployment-123", "claude-opus-20260922"} {
		if _, err := versionedCatalogLabel("opus", resolved, "Opus"); err == nil {
			t.Errorf("unknown version accepted: %q", resolved)
		}
	}
	if _, err := parseModelCatalog([]byte(`{"models":[{"value":"opus","displayName":"Opus"}]}`)); err == nil {
		t.Fatal("bare alias replaced the previous versioned catalog")
	}
}
