package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/teamswyg/riido-daemon/internal/cliinstallation"
)

func TestDoctorPathUsesInstalledCommand(t *testing.T) {
	for _, tc := range []struct {
		name, marker, command string
	}{
		{"production", "", "riido"},
		{"staging", "staging\n", "riido-staging"},
		{"unknown marker", "other\n", "riido"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			exe := filepath.Join(dir, "riido")
			if err := os.WriteFile(exe, nil, 0o700); err != nil {
				t.Fatal(err)
			}
			if tc.marker != "" {
				if err := os.WriteFile(filepath.Join(dir, cliinstallation.ChannelMarkerName), []byte(tc.marker), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			for _, outcome := range []string{"same", "missing", "shadowed"} {
				t.Run(outcome, func(t *testing.T) {
					c := contextIO{
						executable: func() (string, error) { return exe, nil },
						getenv:     func(string) string { return "staging" },
						lookPath: func(name string) (string, error) {
							if name != tc.command {
								t.Errorf("looked up %q; want installed command %q", name, tc.command)
							}
							switch outcome {
							case "missing":
								return "", exec.ErrNotFound
							case "shadowed":
								return filepath.Join(dir, "other", name), nil
							default:
								return exe, nil
							}
						},
					}
					check := c.doctorPath()
					if outcome == "same" {
						if check.Status != doctorOK {
							t.Fatalf("matching install must pass: %+v", check)
						}
					} else if check.Status != doctorWarn || !strings.Contains(check.Detail, tc.command) {
						t.Fatalf("missing/shadowed command must warn with correct name: %+v", check)
					}
				})
			}
		})
	}
}

func TestDoctorPathMissingCommandGuidance(t *testing.T) {
	home := t.TempDir()
	install := func(parts ...string) string {
		t.Helper()
		exe := filepath.Join(append([]string{home}, parts...)...)
		if err := os.MkdirAll(filepath.Dir(exe), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(exe, nil, 0o700); err != nil {
			t.Fatal(err)
		}
		return exe
	}
	production := install(".riido", "bin", "riido")
	staging := install(".riido-staging", "libexec", "riido")
	link := filepath.Join(home, ".riido-staging", "bin", "riido-staging")
	if err := os.MkdirAll(filepath.Dir(link), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(staging, link); err != nil {
		t.Skip(err)
	}
	custom := install("tools", "riido")
	export := func(dir, profile string) string {
		file := filepath.Join(home, profile)
		return `echo 'export PATH="` + dir + `:$PATH"' >> ` + file + " && . " + file
	}
	desktop := "Riido Desktop 설정에서 터미널 연결을 켜세요"
	for _, tc := range []struct {
		name, goos, shell, exe, command, want string
	}{
		{"zsh", "darwin", "/bin/zsh", production, "riido", export(filepath.Dir(production), ".zshrc")},
		{"mac bash", "darwin", "/bin/bash", production, "riido", export(filepath.Dir(production), ".bash_profile")},
		{"linux bash", "linux", "/usr/bin/bash", production, "riido", export(filepath.Dir(production), ".bashrc")},
		{"other shell", "linux", "", production, "riido", export(filepath.Dir(production), ".profile")},
		{"fish", "darwin", "/opt/homebrew/bin/fish", production, "riido", "fish_add_path " + filepath.Dir(production)},
		{"windows", "windows", "", production, "riido", "$env:Path = '" + filepath.Dir(production) + ";' + $env:Path"},
		{"staging package", "darwin", "/bin/zsh", staging, "riido-staging", export(filepath.Dir(link), ".zshrc")},
		{"staging link", "darwin", "/bin/zsh", link, "riido-staging", export(filepath.Dir(link), ".zshrc")},
		{"custom folder", "darwin", "/bin/zsh", custom, "riido", export(filepath.Dir(custom), ".zshrc")},
		{"unknown", "darwin", "/bin/zsh", "", "riido", "설치 스크립트를 다시 실행"},
		{"desktop bundle", "darwin", "/bin/zsh", install("Riido.app", "Contents", "Resources", "riido"), "riido", desktop},
		{"desktop package", "darwin", "/bin/zsh", install("riido-desktop", "ai-agent-daemon-riido-v2", "bin", "riido"), "riido", desktop},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := contextIO{getenv: func(name string) string { return map[string]string{"HOME": home, "SHELL": tc.shell}[name] }}
			got := c.missingPathDetail(tc.goos, tc.exe, tc.command)
			if !strings.Contains(got, tc.command+"를 찾지 못했습니다") || !strings.HasSuffix(got, tc.want) && tc.name != "unknown" || !strings.Contains(got, tc.want) {
				t.Fatalf("detail = %q; want %q", got, tc.want)
			}
			if tc.want != desktop && strings.Contains(got, "Desktop") {
				t.Fatalf("installer copy points at Desktop: %q", got)
			}
		})
	}
}
