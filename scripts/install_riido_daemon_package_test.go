package scripts_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestInstallRiidoDaemonInstallsHelperPackageBesideBinary(t *testing.T) {
	fixture := newInstallFixture(t)
	writePackageAssets(t, fixture, helperPackage("v-test"))
	installDir := t.TempDir()
	out, err := runInstaller(t, fixture, installDir, "RIIDO_DAEMON_VERSION=v-test")
	if err != nil {
		t.Fatalf("install failed: %v\n%s", err, out)
	}
	if got := mustRead(t, filepath.Join(installDir, "VERSION")); got != "v-test\n" {
		t.Fatalf("VERSION = %q", got)
	}
	if got := mustRead(t, filepath.Join(installDir, "RiidoCLIAuthHelper.app/Contents/Info.plist")); got != "new helper\n" {
		t.Fatalf("helper Info.plist = %q", got)
	}
	if _, err := os.Stat(filepath.Join(installDir, "CLI_AUTH_HELPER.json")); err != nil {
		t.Fatalf("helper manifest missing: %v", err)
	}
	for _, want := range []string{"riido auth login", "먼저 아래 명령을 실행해야 riido를 쓸 수 있어요", ".zshrc"} {
		if !strings.Contains(out, want) {
			t.Fatalf("output missing %q:\n%s", want, out)
		}
	}
}

func TestInstallRiidoDaemonReplacesOldHelperAndRemovesStaleOne(t *testing.T) {
	fixture := newInstallFixture(t)
	installDir := t.TempDir()
	oldHelper := filepath.Join(installDir, "RiidoCLIAuthHelper.app/Contents")
	if err := os.MkdirAll(oldHelper, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(oldHelper, "old-only"), []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(installDir, "CLI_AUTH_HELPER.json"), []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	writePackageAssets(t, fixture, helperPackage("v-test"))
	if out, err := runInstaller(t, fixture, installDir, "RIIDO_DAEMON_VERSION=v-test"); err != nil {
		t.Fatalf("install failed: %v\n%s", err, out)
	}
	if _, err := os.Stat(filepath.Join(oldHelper, "old-only")); !os.IsNotExist(err) {
		t.Fatalf("old helper file survived replacement: %v", err)
	}
	// A legacy package (no helper) must not leave the previous helper behind.
	writePackageAssets(t, fixture, []packageEntry{{"riido", "new daemon\n"}, {"VERSION", "v-legacy\n"}})
	out, err := runInstaller(t, fixture, installDir, "RIIDO_DAEMON_VERSION=v-legacy")
	if err != nil {
		t.Fatalf("legacy install failed: %v\n%s", err, out)
	}
	for _, name := range []string{"RiidoCLIAuthHelper.app", "CLI_AUTH_HELPER.json"} {
		if _, err := os.Lstat(filepath.Join(installDir, name)); !os.IsNotExist(err) {
			t.Fatalf("%s survived a legacy install: %v", name, err)
		}
	}
	if strings.Contains(out, "riido auth login") {
		t.Fatalf("legacy install suggested login without a helper:\n%s", out)
	}
}

func TestInstallRiidoDaemonRejectsIncompleteHelperBeforeTouchingBinary(t *testing.T) {
	fixture := newInstallFixture(t)
	installDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(installDir, "riido"), []byte("old daemon\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	writePackageAssets(t, fixture, []packageEntry{{"riido", "new daemon\n"}, {"VERSION", "v-test\n"}, {"CLI_AUTH_HELPER.json", "{}"}})
	out, err := runInstaller(t, fixture, installDir, "RIIDO_DAEMON_VERSION=v-test")
	if err == nil || !strings.Contains(out, "incomplete RiidoCLIAuthHelper.app") {
		t.Fatalf("incomplete helper accepted: err=%v\n%s", err, out)
	}
	if got := mustRead(t, filepath.Join(installDir, "riido")); got != "old daemon\n" {
		t.Fatalf("existing binary changed: %q", got)
	}
}

func TestInstallRiidoDaemonStagingChannelUsesCDNPackageVersion(t *testing.T) {
	fixture := newInstallFixture(t)
	writePackageAssets(t, fixture, helperPackage("v0.0.103-staging.cli"))
	installDir := t.TempDir()
	linkDir := filepath.Join(t.TempDir(), "bin")
	out, err := runInstaller(t, fixture, installDir, "RIIDO_DAEMON_CHANNEL=staging", "RIIDO_DAEMON_LINK_DIR="+linkDir)
	if err != nil {
		t.Fatalf("staging install failed: %v\n%s", err, out)
	}
	for _, want := range []string{"riido-daemon version: v0.0.103-staging.cli", "riido-daemon channel: staging", "riido-staging auth login", "PATH=\"" + linkDir} {
		if !strings.Contains(out, want) {
			t.Fatalf("output missing %q:\n%s", want, out)
		}
	}
	log := mustRead(t, filepath.Join(fixture.assetDir, "curl.log"))
	if !strings.Contains(log, "https://cdn.riido.io/releases/staging-safe/ai-agent/riido-daemon_darwin_arm64.tar.gz") || strings.Contains(log, "api.github.com") {
		t.Fatalf("staging channel used the wrong source:\n%s", log)
	}
	// RIID-6036: the staging command is a link beside, not over, production riido.
	if got := mustRead(t, filepath.Join(installDir, "INSTALL_CHANNEL")); got != "staging\n" {
		t.Fatalf("marker = %q", got)
	}
	target, err := os.Readlink(filepath.Join(linkDir, "riido-staging"))
	if err != nil || target != filepath.Join(installDir, "riido") {
		t.Fatalf("riido-staging link = %q, %v", target, err)
	}
	if _, err := os.Lstat(filepath.Join(linkDir, "riido")); !os.IsNotExist(err) {
		t.Fatalf("staging put a riido command on PATH: %v", err)
	}
}

// Production keeps riido in its own directory; a later production install
// removes a staging marker left by an earlier channel install there.
func TestInstallRiidoDaemonLatestChannelUsesSafeFeedAsProduction(t *testing.T) {
	fixture := newInstallFixture(t)
	writePackageAssets(t, fixture, helperPackage("v0.1.1"))
	installDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(installDir, "INSTALL_CHANNEL"), []byte("staging\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	linkDir := filepath.Join(t.TempDir(), "bin")
	out, err := runInstaller(t, fixture, installDir, "RIIDO_DAEMON_CHANNEL=latest", "RIIDO_DAEMON_LINK_DIR="+linkDir)
	if err != nil {
		t.Fatalf("latest install failed: %v\n%s", err, out)
	}
	log := mustRead(t, filepath.Join(fixture.assetDir, "curl.log"))
	if !strings.Contains(log, "https://cdn.riido.io/releases/safe/ai-agent/riido-daemon_darwin_arm64.tar.gz") {
		t.Fatalf("latest channel used the wrong source:\n%s", log)
	}
	if _, err := os.Stat(filepath.Join(installDir, "INSTALL_CHANNEL")); !os.IsNotExist(err) {
		t.Fatalf("production install kept the staging marker: %v", err)
	}
	if _, err := os.Lstat(linkDir); !os.IsNotExist(err) {
		t.Fatalf("production install created the staging link dir: %v", err)
	}
	if !strings.Contains(out, "riido auth login") || strings.Contains(out, "riido-staging") {
		t.Fatalf("production next steps wrong:\n%s", out)
	}
}

func TestInstallRiidoDaemonRejectsInvalidChannelInput(t *testing.T) {
	fixture := newInstallFixture(t)
	for name, env := range map[string][]string{
		"unknown channel":     {"RIIDO_DAEMON_CHANNEL=nightly"},
		"channel and version": {"RIIDO_DAEMON_CHANNEL=staging", "RIIDO_DAEMON_VERSION=v1"},
		"plain http CDN":      {"RIIDO_DAEMON_CHANNEL=staging", "RIIDO_DAEMON_CDN_BASE=http://cdn.example"},
	} {
		installDir := t.TempDir()
		if out, err := runInstaller(t, fixture, installDir, env...); err == nil {
			t.Fatalf("%s: accepted\n%s", name, out)
		}
		if _, err := os.Stat(filepath.Join(installDir, "riido")); !os.IsNotExist(err) {
			t.Fatalf("%s: installed a binary", name)
		}
	}
}

func TestInstallRiidoDaemonWarnsWhenAnotherRiidoShadowsInstall(t *testing.T) {
	fixture := newInstallFixture(t)
	installDir := t.TempDir()
	shadowDir := t.TempDir()
	writeExecutable(t, filepath.Join(shadowDir, "riido"), "#!/bin/sh\n")
	path := fixture.binDir + string(os.PathListSeparator) + shadowDir + string(os.PathListSeparator) + installDir + string(os.PathListSeparator) + os.Getenv("PATH")
	out, err := runInstaller(t, fixture, installDir, "RIIDO_DAEMON_VERSION=v-test", "PATH="+path)
	if err != nil {
		t.Fatalf("install failed: %v\n%s", err, out)
	}
	if !strings.Contains(out, "먼저 찾는 riido는 "+filepath.Join(shadowDir, "riido")) || strings.Contains(out, "먼저 아래 명령을 실행해야 riido를 쓸 수 있어요") {
		t.Fatalf("shadow warning missing:\n%s", out)
	}
}

// A relative RIIDO_DAEMON_INSTALL_DIR still yields a riido-staging link that
// resolves to the installed binary.
func TestInstallRiidoDaemonStagingLinkResolvesRelativeInstallDir(t *testing.T) {
	fixture := newInstallFixture(t)
	writePackageAssets(t, fixture, helperPackage("v0.1.1"))
	work := t.TempDir()
	linkDir := filepath.Join(t.TempDir(), "bin")
	script, err := filepath.Abs("install-riido-daemon.sh")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("sh", script)
	cmd.Dir = work
	cmd.Env = append(os.Environ(),
		"PATH="+fixture.binDir+string(os.PathListSeparator)+os.Getenv("PATH"),
		"RIIDO_DAEMON_INSTALL_DIR=local/libexec",
		"RIIDO_DAEMON_LINK_DIR="+linkDir,
		"RIIDO_DAEMON_CHANNEL=staging",
		"INSTALL_FIXTURE_DIR="+fixture.assetDir,
		"INSTALL_MARKER="+filepath.Join(t.TempDir(), "marker"),
		"HOME="+t.TempDir(),
		"SHELL=/bin/zsh",
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("install failed: %v\n%s", err, out)
	}
	resolved, err := filepath.EvalSymlinks(filepath.Join(linkDir, "riido-staging"))
	if err != nil {
		t.Fatalf("riido-staging does not resolve: %v", err)
	}
	want, _ := filepath.EvalSymlinks(filepath.Join(work, "local", "libexec", "riido"))
	if resolved != want {
		t.Fatalf("riido-staging -> %s, want %s", resolved, want)
	}
}

func TestInstallerFailureRestoresStagingPackage(t *testing.T) {
	fixture := newInstallFixture(t)
	root, links := t.TempDir(), t.TempDir()
	writePackageAssets(t, fixture, helperPackage("v0.1.43"))
	if out, err := runInstaller(t, fixture, root, "RIIDO_DAEMON_CHANNEL=staging", "RIIDO_DAEMON_LINK_DIR="+links); err != nil {
		t.Fatalf("initial install: %v %s", err, out)
	}
	previous := map[string]string{
		"riido": "original", "VERSION": "v0.1.43\n", "INSTALL_CHANNEL": "staging\n",
		"RiidoCLIAuthHelper.app/Contents/Info.plist": "original helper", "CLI_AUTH_HELPER.json": "original manifest",
	}
	for name, data := range previous {
		if err := os.WriteFile(filepath.Join(root, name), []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	writePackageAssets(t, fixture, helperPackage("v0.1.49"))
	writeExecutable(t, filepath.Join(fixture.binDir, "install"), "#!/bin/sh\necho partial > \"$4\"\nexit 71\n")
	out, err := runInstaller(t, fixture, root, "RIIDO_DAEMON_CHANNEL=latest")
	if err == nil {
		t.Fatalf("install succeeded despite simulated I/O failure: %s", out)
	}
	for name, data := range previous {
		if got := mustRead(t, filepath.Join(root, name)); got != data {
			t.Errorf("restoring %s: got %q, want %q", name, got, data)
		}
	}
	if _, err := os.Lstat(filepath.Join(root, ".riido-install.lock")); !os.IsNotExist(err) {
		t.Fatalf("left lock: %v", err)
	}
}

func TestInstallerPreservesActiveRecoveryDirectory(t *testing.T) {
	fixture := newInstallFixture(t)
	root := t.TempDir()
	lock := filepath.Join(root, ".riido-install.lock")
	if err := os.Mkdir(lock, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(lock, "VERSION"), []byte("backup"), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := runInstaller(t, fixture, root, "RIIDO_DAEMON_VERSION=v-test"); err == nil || !strings.Contains(out, ".riido-install.lock") {
		t.Fatalf("concurrent install: %v %s", err, out)
	}
	if got := mustRead(t, filepath.Join(lock, "VERSION")); got != "backup" {
		t.Fatalf("backup changed to %q", got)
	}
}

// The printed steps alone must make a new terminal find the command.
func TestInstallRiidoDaemonPathGuidanceWorksForEachShell(t *testing.T) {
	for _, channel := range []string{"latest", "staging"} {
		command, folder := "riido", ".riido"
		if channel == "staging" {
			command, folder = "riido-staging", ".riido-staging"
		}
		for shell, profile := range map[string]string{"zsh": ".zshrc", "bash": ".bash_profile", "fish": "", "sh": ".profile"} {
			t.Run(channel+"/"+shell, func(t *testing.T) {
				fixture := newInstallFixture(t)
				entries := helperPackage("v-test")
				entries[0].body = "#!/bin/sh\necho ran:$1\n"
				writePackageAssets(t, fixture, entries)
				home := t.TempDir()
				out, err := runInstaller(t, fixture, "", "RIIDO_DAEMON_CHANNEL="+channel, "HOME="+home, "SHELL=/bin/"+shell)
				if err != nil {
					t.Fatalf("install failed: %v\n%s", err, out)
				}
				_, rest, found := strings.Cut(out, "먼저 아래 명령을 실행해야 "+command+"를 쓸 수 있어요:\n")
				step, after, _ := strings.Cut(rest, "\n")
				if !found || !strings.Contains(after, "그다음 같은 터미널에서 실행하세요:\n  "+command+" doctor") {
					t.Fatalf("PATH is not the first step:\n%s", out)
				}
				dir := filepath.Join(home, folder, "bin")
				if shell == "fish" {
					if strings.TrimSpace(step) != "fish_add_path "+dir {
						t.Fatalf("fish step = %q", step)
					}
					return
				}
				run := exec.Command("/bin/sh", "-c", step+"\n"+command+" doctor && "+command+" help")
				run.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + home}
				if got, err := run.CombinedOutput(); err != nil || string(got) != "ran:doctor\nran:help\n" {
					t.Fatalf("following the guidance: %v\n%s", err, got)
				}
				if saved := mustRead(t, filepath.Join(home, profile)); !strings.Contains(saved, dir) {
					t.Fatalf("%s = %q", profile, saved)
				}
			})
		}
	}
}

func TestInstallRiidoDaemonSkipsPathGuidanceWhenPresent(t *testing.T) {
	fixture := newInstallFixture(t)
	installDir := t.TempDir()
	path := installDir + string(os.PathListSeparator) + fixture.binDir + string(os.PathListSeparator) + os.Getenv("PATH")
	out, err := runInstaller(t, fixture, installDir, "RIIDO_DAEMON_VERSION=v-test", "PATH="+path)
	if err != nil || strings.Contains(out, "먼저") || strings.Contains(out, "PATH") || !strings.Contains(out, "다음 단계:\n  riido doctor") {
		t.Fatalf("unneeded PATH guidance: %v\n%s", err, out)
	}
}
