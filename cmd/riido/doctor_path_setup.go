package main

import (
	"path/filepath"
	"strings"

	"github.com/teamswyg/riido-daemon/internal/cliinstallation"
)

// desktopManagedCLI reports whether the Riido app owns this executable: the
// macOS app bundle, or the ai-agent-daemon* folder where the app keeps the
// package it downloads. Everything else is an installer or manual install.
func desktopManagedCLI(executable string) bool {
	path := executable
	if resolved, err := filepath.EvalSymlinks(executable); err == nil {
		path = resolved
	}
	path = filepath.ToSlash(path)
	return strings.Contains(path, ".app/Contents/") || strings.Contains(path, "/ai-agent-daemon")
}

// missingPathDetail names the step that makes the command available. It must
// match print_next_steps in scripts/install-riido-daemon.sh.
func (c contextIO) missingPathDetail(goos, executable, command string) string {
	missing := "터미널 PATH에서 " + command + "를 찾지 못했습니다. "
	if executable != "" && desktopManagedCLI(executable) {
		return missing + "Riido Desktop 설정에서 터미널 연결을 켜세요"
	}
	dir := installedPathDir(executable, command, c.getenv("HOME"))
	if dir == "" {
		return missing + "설치 스크립트를 다시 실행하고 마지막에 나오는 PATH 안내를 따르세요"
	}
	return missing + "먼저 다음 명령을 실행해야 " + command + "를 쓸 수 있습니다: " + pathSetupCommand(goos, c.getenv("SHELL"), c.getenv("HOME"), dir)
}

// installedPathDir finds the folder that belongs on PATH: the installer's
// default command folder when it holds this install, or else the folder the
// command was started from.
func installedPathDir(executable, command, home string) string {
	if executable == "" {
		return ""
	}
	if home != "" {
		folder := ".riido"
		if command == cliinstallation.CommandName(cliinstallation.ChannelStaging) {
			folder = ".riido-staging"
		}
		dir := filepath.Join(home, folder, "bin")
		if sameFile(filepath.Join(dir, command), executable) {
			return dir
		}
	}
	if strings.TrimSuffix(filepath.Base(executable), ".exe") == command {
		return filepath.Dir(executable)
	}
	return ""
}

func pathSetupCommand(goos, shell, home, dir string) string {
	if goos == "windows" {
		quoted := "'" + strings.ReplaceAll(dir, "'", "''") + ";'"
		return "[Environment]::SetEnvironmentVariable('Path', " + quoted + " + [Environment]::GetEnvironmentVariable('Path', 'User'), 'User'); $env:Path = " + quoted + " + $env:Path"
	}
	profile := ".profile"
	switch filepath.Base(shell) {
	case "zsh":
		profile = ".zshrc"
	case "bash":
		profile = ".bashrc"
		if goos == "darwin" {
			profile = ".bash_profile"
		}
	case "fish":
		return "fish_add_path " + dir
	}
	profile = filepath.Join(home, profile)
	return `echo 'export PATH="` + dir + `:$PATH"' >> ` + profile + " && . " + profile
}
