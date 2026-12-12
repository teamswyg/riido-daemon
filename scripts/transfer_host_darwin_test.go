package scripts_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestTransferHostRejectsUntrustedStagingApps(t *testing.T) {
	for _, tc := range []struct{ name, id, reason string }{
		{"official ID with ad hoc signature", "com.riido.staging.app", "STAGING_PUBLISHER_REQUIRED"},
		{"unrelated staging app", "org.example.staging", "STAGING_APP_REQUIRED"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			var apps []string
			for _, version := range []string{"1.1.3", "1.2.6"} {
				app := filepath.Join(dir, version+".app")
				contents := filepath.Join(app, "Contents")
				bin := filepath.Join(contents, "MacOS", "fixture")
				if err := os.MkdirAll(filepath.Dir(bin), 0o755); err != nil {
					t.Fatal(err)
				}
				info := fmt.Sprintf(`<?xml version="1.0"?><plist version="1.0"><dict>
<key>CFBundlePackageType</key><string>APPL</string><key>CFBundleExecutable</key><string>fixture</string>
<key>CFBundleIdentifier</key><string>%s</string><key>CFBundleShortVersionString</key><string>%s</string></dict></plist>`, tc.id, version)
				if err := os.WriteFile(filepath.Join(contents, "Info.plist"), []byte(info), 0o644); err != nil {
					t.Fatal(err)
				}
				for _, args := range [][]string{
					{"/bin/cp", "/bin/echo", bin},
					{"/usr/bin/codesign", "--force", "--sign", "-", app},
					{"/usr/bin/codesign", "--verify", "--deep", "--strict", app},
				} {
					if out, err := exec.Command(args[0], args[1:]...).CombinedOutput(); err != nil {
						t.Fatalf("fixture %s: %v %s", args[0], err, out)
					}
				}
				apps = append(apps, app)
			}
			out, err := exec.Command("sh", "riido-cli-qa/check-transfer-host.sh", "isolated-fixture-user", apps[0], apps[1]).CombinedOutput()
			if err == nil || !strings.Contains(string(out), tc.reason) || strings.Contains(string(out), "Verified staged apps") {
				t.Fatalf("expected %s before console validation, got %v %s", tc.reason, err, out)
			}
		})
	}
}
