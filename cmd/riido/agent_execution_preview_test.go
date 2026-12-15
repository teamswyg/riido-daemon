package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/standalonecli"
)

func TestAgentPreviewWarnsOfflineWithoutChangingResult(t *testing.T) {
	result := standalonecli.AgentExecutionResult{Action: "agent-start", DryRun: true}
	online := agentExecutionEnvelope("cli_0123456789abcdef", result)
	if len(online.Warnings) != 0 {
		t.Fatalf("unexpected online warning: %v", online.Warnings)
	}
	result.PreviewOffline = true
	env := agentExecutionEnvelope(online.RequestID, result)
	var stdout, stderr bytes.Buffer
	c := contextIO{stdout: &stdout, stderr: &stderr}
	if err := c.succeed(true, env, nil); err != nil {
		t.Fatal(err)
	}
	var wire struct {
		Data     json.RawMessage      `json:"data"`
		Warnings []contextcli.Warning `json:"warnings"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &wire); err != nil {
		t.Fatal(err)
	}
	want, err := json.Marshal(online.Data)
	if err != nil {
		t.Fatal(err)
	}
	var flat bytes.Buffer
	if err := json.Compact(&flat, wire.Data); err != nil {
		t.Fatal(err)
	}
	if len(wire.Warnings) != 1 || wire.Warnings[0].Code != "AGENT_OFFLINE" || stderr.Len() != 0 || !bytes.Equal(want, flat.Bytes()) {
		t.Fatalf("unexpected JSON output %s %s", stdout.String(), stderr.String())
	}
	stdout.Reset()
	if err := c.succeed(false, env, nil); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stderr.String(), "오프라인") || !strings.Contains(stderr.String(), "AGENT_OFFLINE") {
		t.Fatalf("missing terminal warning %q", stderr.String())
	}
}
