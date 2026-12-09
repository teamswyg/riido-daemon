package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	if os.Getenv("RIIDO_TEST_CATALOG_REFRESH") != "1" {
		os.Exit(m.Run())
	}
	var request map[string]any
	if json.NewDecoder(os.Stdin).Decode(&request) != nil {
		os.Exit(2)
	}
	fmt.Printf("{\"type\":\"control_response\",\"response\":{\"subtype\":\"success\",\"request_id\":%q,\"response\":{\"models\":[{\"value\":\"opus\",\"displayName\":\"Opus native\"},{\"value\":\"sonnet\",\"displayName\":\"Sonnet native\"}]}}}\n", request["request_id"])
	time.Sleep(time.Minute)
	os.Exit(0)
}

func TestRefreshSingleProviderPreservesOtherSnapshots(t *testing.T) {
	t.Setenv("RIIDO_TEST_CATALOG_REFRESH", "1")
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("RIIDO_CLAUDE_PATH", executable)
	original := catalog{SchemaVersion: "riido-provider-model-catalog.v1", Providers: map[string][]model{}}
	for _, provider := range requiredProviders {
		original.Providers[provider] = []model{{ModelID: provider + "-a", Label: "A"}, {ModelID: provider + "-b", Label: "B"}}
	}
	body, err := json.Marshal(original)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "catalog.json")
	if err := os.WriteFile(path, body, 0o600); err != nil {
		t.Fatal(err)
	}
	updated, err := refreshProviderCatalog(path, "claude")
	if err != nil {
		t.Fatal(err)
	}
	for _, provider := range requiredProviders {
		if provider != "claude" && !reflect.DeepEqual(original.Providers[provider], updated.Providers[provider]) {
			t.Fatalf("unrelated provider changed: %s", provider)
		}
	}
	if updated.Providers["claude"][0].Label != "Opus native" {
		t.Fatalf("native snapshot not refreshed: %+v", updated.Providers["claude"])
	}
	if _, err := refreshProviderCatalog(path, "unknown"); err == nil {
		t.Fatal("unknown provider accepted")
	}
}
