package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"

	"github.com/teamswyg/riido-contracts/hostintegration"
	"github.com/teamswyg/riido-daemon/internal/agentbridge"
	"github.com/teamswyg/riido-daemon/internal/cliui"
	"github.com/teamswyg/riido-daemon/internal/contextcli"
)

const setupUsage = "riido setup [--check] [도구]"

type (
	setupProbe   func(context.Context, string) (agentbridge.DetectResult, error)
	setupInstall func(context.Context, []string) error
)

func runProviderSetup(c contextIO, args []string) error {
	if c.environment().Mode == contextcli.ModeAgent {
		return errors.New("AI 도구 설정은 개인 터미널에서 riido setup으로 열어 주세요")
	}
	in, _ := c.stdin.(*os.File)
	interactive := in != nil && cliui.ForegroundTerminal(in) && humanTerminal(c.stdout).Interactive
	install := func(ctx context.Context, argv []string) error {
		cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
		cmd.Stdin, cmd.Stdout, cmd.Stderr = c.stdin, c.stdout, c.stderr
		return cmd.Run()
	}
	return providerSetup(context.Background(), c, args, runtime.GOOS, interactive, probeSetupProvider, install)
}

func probeSetupProvider(ctx context.Context, name string) (agentbridge.DetectResult, error) {
	for _, adapter := range builtinAgentAdapters() {
		if adapter.Name() == name {
			return adapter.Detect(ctx, agentbridge.DetectEnv{})
		}
	}
	return agentbridge.DetectResult{}, fmt.Errorf("지원하는 AI 도구를 확인하세요: %s", setupUsage)
}

func setupProviderNames() []string {
	var names []string
	for _, adapter := range builtinAgentAdapters() {
		names = append(names, adapter.Name())
	}
	return names
}

func setupStatus(result agentbridge.DetectResult) string {
	switch {
	case result.DiagnosticCode == hostintegration.ProviderDiagnosticExecutableMissing:
		return "설치 파일을 찾지 못했어요"
	case result.DiagnosticCode == hostintegration.ProviderDiagnosticLoginRequired:
		return "설치됨 · 도구에서 로그인하세요"
	case result.HealthStatus == hostintegration.ProviderHealthHealthy && result.Available:
		return "설치됨 · 사용 가능"
	case result.Executable != "":
		return "설치됨 · 도구에서 버전과 계정 상태를 확인하세요"
	default:
		return "상태 확인 필요"
	}
}

func providerSetup(ctx context.Context, c contextIO, args []string, platform string, interactive bool, probe setupProbe, install setupInstall) error {
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		printCommandHelp(c.stdout, humanTerminal(c.stdout), commandHelpCatalog["setup"])
		return nil
	}
	check, selected, err := parseSetupArgs(args)
	if err != nil {
		return err
	}
	names := setupProviderNames()
	if check || !interactive {
		if selected != "" {
			names = []string{selected}
		}
		var failures []error
		for _, name := range names {
			result, probeErr := probe(ctx, name)
			if probeErr != nil {
				fmt.Fprintf(c.stdout, "%s (%s) · 상태 확인 실패\n", setupProviders[name].label, name)
				failures = append(failures, fmt.Errorf("%s: %w", name, probeErr))
				continue
			}
			fmt.Fprintf(c.stdout, "%s (%s) · %s\n", setupProviders[name].label, name, setupStatus(result))
		}
		if !check {
			fmt.Fprintln(c.stdout, "설치하려면 터미널에서 riido setup을 실행하세요.")
		}
		return errors.Join(failures...)
	}
	reader := bufio.NewReader(c.stdin)
	if selected == "" {
		for i, name := range names {
			fmt.Fprintf(c.stdout, "%d. %s (%s)\n", i+1, setupProviders[name].label, name)
		}
		fmt.Fprint(c.stdout, "설정할 도구 번호를 입력하세요 (Enter로 종료): ")
		line, readErr := reader.ReadString('\n')
		if errors.Is(readErr, io.EOF) {
			return nil
		}
		if readErr != nil {
			return readErr
		}
		line = strings.TrimSpace(line)
		if line == "" {
			return nil
		}
		n, parseErr := strconv.Atoi(line)
		if parseErr != nil || n < 1 || n > len(names) {
			return errors.New("목록에 있는 도구 번호를 입력하세요")
		}
		selected = names[n-1]
	}
	result, err := probe(ctx, selected)
	if err != nil {
		return fmt.Errorf("%s 상태 확인 실패: %w", selected, err)
	}
	writeSelectedSetupStatus(c.stdout, selected, result)
	return setupSelectedProvider(ctx, c, reader, platform, selected, result, probe, install)
}

func parseSetupArgs(args []string) (bool, string, error) {
	check, selected := false, ""
	for _, arg := range args {
		switch {
		case arg == "--check":
			check = true
		case setupProviders[arg].label != "" && selected == "":
			selected = arg
		default:
			return false, "", fmt.Errorf("사용법: %s (도구: %s)", setupUsage, strings.Join(setupProviderNames(), ", "))
		}
	}
	return check, selected, nil
}

func setupSelectedProvider(ctx context.Context, c contextIO, reader *bufio.Reader, platform, selected string, result agentbridge.DetectResult, probe setupProbe, install setupInstall) error {
	info := setupProviders[selected]
	if result.DiagnosticCode != hostintegration.ProviderDiagnosticExecutableMissing {
		fmt.Fprintf(c.stdout, "도구 사용 안내: %s\n", info.guide)
		return nil
	}
	override := "RIIDO_" + strings.ToUpper(selected) + "_PATH"
	if c.getenv(override) != "" {
		return fmt.Errorf("%s에 지정한 실행 파일 경로를 확인한 뒤 riido setup %s를 다시 실행하세요", override, selected)
	}
	command := setupInstallCommand(platform, selected, c.lookPath)
	if len(command) == 0 {
		fmt.Fprintf(c.stdout, "%s 설치 안내: %s\n설치 후 새 터미널에서 riido setup --check %s로 확인하세요.\n", info.label, info.guide, selected)
		return nil
	}
	fmt.Fprintf(c.stdout, "실행할 명령: %s\n%s를 설치할까요? [y/N] ", strings.Join(command, " "), info.label)
	line, err := reader.ReadString('\n')
	if errors.Is(err, io.EOF) {
		line = ""
	} else if err != nil {
		return err
	}
	answer := strings.ToLower(strings.TrimSpace(line))
	if answer != "y" && answer != "yes" && answer != "예" {
		fmt.Fprintln(c.stdout, "설치를 취소했어요.")
		return nil
	}
	if err := install(ctx, command); err != nil {
		return fmt.Errorf("%s 설치에 실패했어요 (%w). 설치 안내: %s", info.label, err, info.guide)
	}
	after, err := probe(ctx, selected)
	if err != nil {
		return err
	}
	writeSelectedSetupStatus(c.stdout, selected, after)
	if after.DiagnosticCode == hostintegration.ProviderDiagnosticExecutableMissing {
		return fmt.Errorf("설치 명령이 끝났지만 실행 파일을 아직 찾을 수 없어요. 새 터미널에서 riido setup --check %s로 확인하세요", selected)
	}
	return nil
}

func writeSelectedSetupStatus(w io.Writer, name string, result agentbridge.DetectResult) {
	fmt.Fprintf(w, "%s · %s\n", setupProviders[name].label, setupStatus(result))
	if name == "claude" && result.DiagnosticCode == hostintegration.ProviderDiagnosticLoginRequired {
		fmt.Fprintln(w, "터미널에서 claude를 실행해 로그인한 뒤 riido setup --check claude로 확인하세요.")
	}
}
