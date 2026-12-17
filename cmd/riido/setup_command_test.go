package main

import (
	"bytes"
	"context"
	"errors"
	"os/exec"
	"slices"
	"strings"
	"testing"

	"github.com/teamswyg/riido-contracts/hostintegration"
	"github.com/teamswyg/riido-daemon/internal/agentbridge"
	"github.com/teamswyg/riido-daemon/internal/contextcli"
)

func TestProviderSetupInstallAndReadBack(t *testing.T) {
	missing := agentbridge.DetectResult{DiagnosticCode: hostintegration.ProviderDiagnosticExecutableMissing}
	signedOut := agentbridge.DetectResult{Executable: "claude", DiagnosticCode: hostintegration.ProviderDiagnosticLoginRequired}
	for _, tt := range []struct {
		name, input                                             string
		args                                                    []string
		interactive, present, detectAfter, wantInstall, wantErr bool
		want                                                    string
	}{
		{name: "select from menu", input: "1\ny\n", interactive: true, detectAfter: true, wantInstall: true, want: "도구에서 로그인하세요"},
		{name: "explicit provider", args: []string{"claude"}, input: "예\r\n", interactive: true, detectAfter: true, wantInstall: true, want: "도구에서 로그인하세요"},
		{name: "declined", args: []string{"claude"}, input: "\n", interactive: true, want: "취소"},
		{name: "incomplete consent", args: []string{"claude"}, input: "y", interactive: true, want: "취소"},
		{name: "already installed needs login", args: []string{"claude"}, input: "yes\n", interactive: true, present: true, want: "로그인"},
		{name: "check only", args: []string{"--check", "claude"}, input: "yes\n", interactive: true, want: "찾지 못했어요"},
		{name: "pipe", args: []string{"claude"}, input: "yes\n", want: "터미널"},
		{name: "manager succeeds but detection still missing", args: []string{"claude"}, input: "yes\n", interactive: true, wantInstall: true, wantErr: true, want: "새 터미널"},
		{name: "unknown option", args: []string{"--install"}, wantErr: true, want: "사용법"},
		{name: "unknown selection", input: "99\n", interactive: true, wantErr: true, want: "번호"},
		{name: "empty selection", interactive: true, want: "설정할 도구 번호"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var out bytes.Buffer
			c := defaultContextIO()
			c.stdin, c.stdout = strings.NewReader(tt.input), &out
			c.getenv = func(string) string { return "" }
			c.lookPath = func(s string) (string, error) {
				if s == "winget" {
					return s, nil
				}
				return "", exec.ErrNotFound
			}
			installed := false
			probe := func(_ context.Context, name string) (agentbridge.DetectResult, error) {
				if name == "claude" && (tt.present || (installed && tt.detectAfter)) {
					return signedOut, nil
				}
				return missing, nil
			}
			install := func(_ context.Context, cmd []string) error {
				want := []string{"winget", "install", "--id", "Anthropic.ClaudeCode", "--exact", "--source", "winget"}
				if installed || !slices.Equal(cmd, want) {
					t.Fatalf("unexpected command %q", cmd)
				}
				installed = true
				return nil
			}
			err := providerSetup(t.Context(), c, tt.args, "windows", tt.interactive, probe, install)
			output := out.String()
			if err != nil {
				output += err.Error()
			}
			if installed != tt.wantInstall || (err != nil) != tt.wantErr || !strings.Contains(output, tt.want) {
				t.Fatalf("installed=%v error=%v output=%s", installed, err, output)
			}
		})
	}
}

func TestProviderSetupCatalogAndManagerFallback(t *testing.T) {
	available := func(s string) (string, error) { return s, nil }
	for _, name := range setupProviderNames() {
		if setupProviders[name].label == "" || !strings.HasPrefix(setupProviders[name].guide, "https://") {
			t.Errorf("missing setup info for %s", name)
		}
	}
	if got := setupInstallCommand("darwin", "claude", available); !slices.Equal(got, []string{"brew", "install", "--cask", "claude-code"}) {
		t.Fatal(got)
	}
	if got := setupInstallCommand("linux", "gemini", available); !slices.Equal(got, []string{"npm", "install", "-g", "@google/gemini-cli"}) {
		t.Fatal(got)
	}
	c := defaultContextIO()
	var out bytes.Buffer
	c.stdout = &out
	c.stdin = strings.NewReader("yes\n")
	c.getenv = func(string) string { return "" }
	c.lookPath = func(string) (string, error) { return "", exec.ErrNotFound }
	probe := func(context.Context, string) (agentbridge.DetectResult, error) {
		return agentbridge.DetectResult{DiagnosticCode: hostintegration.ProviderDiagnosticExecutableMissing}, nil
	}
	never := func(context.Context, []string) error { t.Fatal("installer unexpectedly started"); return nil }
	if err := providerSetup(t.Context(), c, []string{"claude"}, "windows", true, probe, never); err != nil || !strings.Contains(out.String(), setupProviders["claude"].guide) {
		t.Fatalf("%v: %s", err, out.String())
	}
	c.getenv = func(string) string { return "configured" }
	if err := providerSetup(t.Context(), c, []string{"claude"}, "windows", true, probe, never); err == nil || !strings.Contains(err.Error(), "RIIDO_CLAUDE_PATH") {
		t.Fatal(err)
	}
	c.getenv = func(key string) string {
		if key == contextcli.EnvRunToken {
			return "test"
		}
		return ""
	}
	if err := runProviderSetup(c, []string{"claude"}); err == nil {
		t.Fatal("agent could start provider setup")
	}
	wantErr := errors.New("probe failed")
	fail := func(context.Context, string) (agentbridge.DetectResult, error) {
		return agentbridge.DetectResult{}, wantErr
	}
	if err := providerSetup(t.Context(), c, []string{"--check"}, "windows", false, fail, never); !errors.Is(err, wantErr) {
		t.Fatal(err)
	}
}

func TestProviderSetupHelpIsReadOnly(t *testing.T) {
	for _, flag := range []string{"--help", "-h"} {
		t.Run(flag, func(t *testing.T) {
			var out bytes.Buffer
			in := strings.NewReader("1\ny\n")
			c := defaultContextIO()
			c.stdin, c.stdout = in, &out
			// No detector or installer is needed, even with consent-like input.
			if err := providerSetup(t.Context(), c, []string{flag}, "windows", true, nil, nil); err != nil {
				t.Fatal(err)
			}
			if int64(in.Len()) != in.Size() {
				t.Fatal("help consumed terminal input")
			}
			for _, want := range []string{setupUsage, "$ riido setup\n", "$ riido setup --check claude", "Claude Code", "로그인", "y", "Enter", "취소"} {
				if !strings.Contains(out.String(), want) {
					t.Fatalf("missing %q in help:\n%s", want, out.String())
				}
			}
		})
	}
}
