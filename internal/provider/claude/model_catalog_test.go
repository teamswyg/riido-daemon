package claude

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	mode := os.Getenv("RIIDO_TEST_CLAUDE_CATALOG_HELPER")
	if mode == "" {
		os.Exit(m.Run())
	}
	if mode == "hang" {
		time.Sleep(time.Minute)
		os.Exit(0)
	}
	if mode == "overflow" {
		fmt.Print(strings.Repeat("x", (1<<20)+1))
		time.Sleep(time.Minute)
		os.Exit(0)
	}
	var request struct {
		Type      string `json:"type"`
		RequestID string `json:"request_id"`
		Request   struct {
			Subtype string `json:"subtype"`
		} `json:"request"`
	}
	if json.NewDecoder(os.Stdin).Decode(&request) != nil || request.Type != "control_request" || request.Request.Subtype != "initialize" {
		os.Exit(2)
	}
	for _, value := range []string{"--no-session-persistence", "--disable-slash-commands", `{"disableAllHooks":true}`, `{"mcpServers":{}}`} {
		if !slices.Contains(os.Args, value) {
			os.Exit(3)
		}
	}
	fmt.Fprintln(os.Stderr, "diagnostic noise must not enter the catalog")
	fmt.Println(`{"type":"control_response","response":{"subtype":"success","request_id":"unrelated","response":{"models":[{"value":"wrong","displayName":"Wrong"}]}}}`)
	body := `{"models":[{"value":"opus","displayName":"Opus 5.5"},{"value":"fable","displayName":"Fable 5.2"}]}`
	if mode == "short" {
		body = `{"models":[{"value":"opus","displayName":"Opus","resolvedModel":"claude-opus-5-5"},{"value":"fable","displayName":"Fable","resolvedModel":"claude-fable-5-2"}]}`
	}
	if mode == "unresolved" {
		body = `{"models":[{"value":"opus","displayName":"Opus"}]}`
	}
	if mode == "error" {
		fmt.Printf("{\"type\":\"control_response\",\"response\":{\"subtype\":\"error\",\"request_id\":%q}}\n", request.RequestID)
	} else {
		fmt.Printf("{\"type\":\"control_response\",\"response\":{\"subtype\":\"success\",\"request_id\":%q,\"response\":%s}}\n", request.RequestID, body)
	}
	time.Sleep(time.Minute)
	os.Exit(0)
}

func TestNativeModelCatalogUsesRuntimeVersionsWithoutAPrompt(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"success", "short"} {
		t.Run(mode, func(t *testing.T) {
			t.Setenv("RIIDO_TEST_CLAUDE_CATALOG_HELPER", mode)
			models, err := ModelCatalog(context.Background(), executable)
			want := []CatalogModel{{ModelID: "opus", Label: "Opus 5.5"}, {ModelID: "fable", Label: "Fable 5.2"}}
			if err != nil || !reflect.DeepEqual(models, want) {
				t.Fatalf("models = %+v, err = %v", models, err)
			}
		})
	}
}

func TestNativeModelCatalogFailureIsBounded(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"error", "overflow", "hang", "unresolved"} {
		t.Run(mode, func(t *testing.T) {
			t.Setenv("RIIDO_TEST_CLAUDE_CATALOG_HELPER", mode)
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			started := time.Now()
			models, err := ModelCatalog(ctx, executable)
			if err == nil || len(models) != 0 || time.Since(started) > 3*time.Second {
				t.Fatalf("unbounded or successful failure: %+v %v", models, err)
			}
		})
	}
}

func TestModelCatalogPreservesNativeIDsAndOmitsOverflow(t *testing.T) {
	models, err := parseModelCatalog([]byte(`{"models":[
		{"value":"default","displayName":"Default (recommended)"},
		{"value":"fable","displayName":"Fable 5.2"},
		{"value":"fable","displayName":"duplicate"},
		{"value":"old","displayName":"Fable 5","overflow":true},
		{"value":"custom/provider-model","displayName":"Pinned provider model"},
		{"value":"empty-label"},
		{"value":""},{"value":"bad\nvalue"}
	]}`))
	want := []CatalogModel{{"fable", "Fable 5.2"}, {"custom/provider-model", "Pinned provider model"}, {"empty-label", "empty-label"}}
	if err != nil || !reflect.DeepEqual(models, want) {
		t.Fatalf("models = %+v, err = %v", models, err)
	}
	for _, body := range []string{`invalid`, `{}`, `{"models":[]}`} {
		if _, err := parseModelCatalog([]byte(body)); err == nil {
			t.Fatalf("invalid catalog accepted: %s", body)
		}
	}
}

func TestModelCatalogKeepsProviderSpecificAndFutureAliasNames(t *testing.T) {
	for _, label := range []string{"Sonnet 4.6", "Sonnet 9.3", "Organization deployment"} {
		body, err := json.Marshal(map[string]any{"models": []map[string]string{{"value": "sonnet", "displayName": label}}})
		if err != nil {
			t.Fatal(err)
		}
		models, err := parseModelCatalog(body)
		if err != nil || len(models) != 1 || models[0].ModelID != "sonnet" || models[0].Label != label {
			t.Fatalf("provider's alias resolution was changed: %+v %v", models, err)
		}
	}
}

func TestNativeDesktopModelCatalog(t *testing.T) {
	executable := os.Getenv("RIIDO_TEST_CLAUDE_APP")
	if os.Getenv("AGENTBRIDGE_INTEGRATION") != "1" || executable == "" {
		t.Skip("native app catalog requires explicit integration opt-in")
	}
	models, err := ModelCatalog(context.Background(), executable)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range models {
		t.Logf("%s: %s", entry.ModelID, entry.Label)
	}
}

func TestModelCatalogUsesResolvedVersionWhenCLILabelOmitsIt(t *testing.T) {
	models, err := parseModelCatalog([]byte(`{"models":[
  {"value":"opus","displayName":"Opus","resolvedModel":"claude-opus-5-5"},
  {"value":"sonnet","displayName":"Sonnet","resolvedModel":"claude-sonnet-4-6"},
  {"value":"fable","displayName":"Fable","resolvedModel":"claude-fable-5-2"},
  {"value":"haiku","displayName":"Haiku","resolvedModel":"claude-haiku-5-5"}
 ]}`))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"Opus 5.5", "Sonnet 4.6", "Fable 5.2", "Haiku 5.5"}
	if len(models) != len(want) {
		t.Fatalf("models = %+v", models)
	}
	for i, model := range models {
		if model.Label != want[i] {
			t.Errorf("CLI model version missing: %s = %q, want %q", model.ModelID, model.Label, want[i])
		}
	}
}
