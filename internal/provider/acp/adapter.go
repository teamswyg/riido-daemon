package acp

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/teamswyg/riido-contracts/hostintegration"
	"github.com/teamswyg/riido-daemon/internal/agentbridge"
	"github.com/teamswyg/riido-daemon/internal/agentbridge/detectutil"
)

// Adapter selects only the explicitly supported native ACP executables.
type Adapter struct{ Provider string }

func (a Adapter) executableName() string {
	if a.Provider == "antigravity" {
		return "agy"
	}
	return a.Provider
}
func (a Adapter) Name() string     { return a.Provider }
func (a Adapter) override() string { return "RIIDO_" + strings.ToUpper(a.Provider) + "_PATH" }
func (a Adapter) Detect(ctx context.Context, env agentbridge.DetectEnv) (agentbridge.DetectResult, error) {
	var exe, activation string
	var ok bool
	if a.managed() {
		exe, activation = managedExecutable(a.Provider)
		ok = exe != ""
	} else {
		exe, ok = detectutil.ResolveExecutable(a.executableName(), env.EnvOverride[a.override()])
	}
	if !ok {
		return agentbridge.DetectResult{HealthStatus: hostintegration.ProviderHealthUnavailable, DiagnosticCode: hostintegration.ProviderDiagnosticExecutableMissing, Reason: a.Provider + " executable not found"}, nil
	}
	res := agentbridge.DetectResult{Available: true, Executable: exe, SupportsStreaming: true, SupportsResume: true, SupportsMCP: true, SupportsToolHooks: true, HealthStatus: hostintegration.ProviderHealthUnknown, DiagnosticCode: hostintegration.ProviderDiagnosticAuthProbeFailed, Reason: "ACP account entitlement is verified when the session starts", Metadata: map[string]string{"protocol": "acp-v1"}}
	if a.managed() {
		res.Metadata["activation"] = activation
	}
	v, reason := providerVersion(ctx, exe, a.Provider)
	res.Version = v
	if reason != "" {
		res.Available = false
		res.DiagnosticCode = hostintegration.ProviderDiagnosticVersionProbeFailed
		res.Reason = reason
		return res, nil
	}
	helpArgs := []string{"--help"}
	if a.Provider == "antigravity" || a.managed() {
		helpArgs = []string{"acp", "--help"}
	}
	help, ok := detectutil.VersionProbe(ctx, exe, helpArgs...)
	supportsACP := strings.Contains(help, "--acp")
	if a.Provider == "muse" {
		supportsACP = strings.Contains(help, "muse acp") && strings.Contains(help, "ACP v1")
	} else if a.Provider == "antigravity" || a.Provider == "gemini_google" {
		normalizedHelp := strings.ToLower(help)
		supportsACP = strings.Contains(normalizedHelp, "acp") && strings.Contains(normalizedHelp, "server")
	}
	if !ok || !supportsACP {
		res.Available = false
		res.DiagnosticCode = hostintegration.ProviderDiagnosticVersionProbeFailed
		res.Reason = "installed CLI does not advertise ACP support"
	}
	return res, nil
}

func (a Adapter) BuildStart(req agentbridge.StartRequest) (agentbridge.StartCommand, error) {
	if a.Provider != "gemini" && a.Provider != "copilot" && a.Provider != "antigravity" && !a.managed() {
		return agentbridge.StartCommand{}, fmt.Errorf("unsupported ACP provider")
	}
	if len(req.CustomArgs) > 0 || len(req.MCPConfig) > 0 {
		return agentbridge.StartCommand{}, fmt.Errorf("ACP custom arguments and inline MCP config are not supported; configure the native runtime")
	}
	exe := req.Executable
	if exe == "" {
		if a.managed() {
			return agentbridge.StartCommand{}, fmt.Errorf("managed runtime is not connected")
		}
		exe = a.executableName()
	}
	args := []string{"--acp"}
	if a.Provider == "muse" {
		args = []string{"acp"}
	} else if a.Provider == "antigravity" || a.Provider == "gemini_google" {
		args = []string{"acp", "--process-per-session"}
	}
	if a.Provider == "copilot" {
		args = append(args, "--stdio", "--no-auto-update")
	}
	if req.Model != "" && a.Provider != "antigravity" && !a.managed() {
		args = append(args, "--model", req.Model)
	}
	keys := make([]string, 0, len(req.Env))
	for k := range req.Env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	env := make([]string, 0, len(keys))
	for _, k := range keys {
		env = append(env, k+"="+req.Env[k])
	}
	if a.Provider == "muse" {
		// Use the account selected during interactive setup, never an inherited API key.
		env = append(env, "MUSE_EXPERIMENTAL_ACP=on", "META_API_KEY=")
	} else if a.Provider == "gemini_google" {
		env = append(env, "GOOGLE_API_KEY=", "GEMINI_API_KEY=")
	}
	return agentbridge.StartCommand{Executable: exe, Args: args, Env: env, Dir: req.Cwd, StdinMode: agentbridge.StdinPipe}, nil
}
func (a Adapter) NewParser() agentbridge.Parser { return NewParser() }
func (a Adapter) Translate(raw agentbridge.RawEvent) ([]agentbridge.Event, []agentbridge.Command, error) {
	if raw.Source == agentbridge.RawSourceStderr {
		return []agentbridge.Event{{Kind: agentbridge.EventLog, Text: string(raw.Bytes)}}, nil, nil
	}
	return nil, nil, nil
}

func (a Adapter) BlockedArgs() []string {
	return []string{"--acp", "--stdio", "--allow-all", "--yolo", "--approval-mode", "--model", "--resume", "--session-id", "--allow-tool", "--allow-all-tools"}
}

func (a Adapter) NewProtocolDriver(req agentbridge.StartRequest) (agentbridge.ProtocolDriver, error) {
	d := newDriver(req)
	d.provider = a.Provider
	return d, nil
}
