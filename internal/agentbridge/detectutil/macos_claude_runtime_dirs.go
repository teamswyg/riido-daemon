package detectutil

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// Claude Desktop prepares its native helper outside the app bundle. Only scan
// that bounded directory while Claude.app is installed; never use the VM helper.
func macOSClaudeRuntimeDirs(home string, apps []string) []string {
	installed := slices.ContainsFunc(apps, func(app string) bool {
		info, err := os.Stat(app)
		return err == nil && info.IsDir()
	})
	if !installed {
		return nil
	}
	root := filepath.Join(home, "Library", "Application Support", "Claude", "claude-code")
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil
	}
	var versions []string
	for _, entry := range entries {
		if entry.IsDir() && desktopVersionParts(entry.Name()) != nil {
			versions = append(versions, entry.Name())
		}
	}
	slices.SortFunc(versions, func(a, b string) int {
		for i, value := range desktopVersionParts(a) {
			if other := desktopVersionParts(b)[i]; value != other {
				if value > other {
					return -1
				}
				return 1
			}
		}
		return 0
	})
	var dirs []string
	for _, version := range versions {
		base := filepath.Join(root, version)
		candidates := []string{filepath.Join(base, "claude.app", "Contents", "MacOS"), base}
		revisions, _ := os.ReadDir(base)
		for i := len(revisions) - 1; i >= 0; i-- {
			if revision := revisions[i]; revision.IsDir() && revision.Name() != "claude.app" {
				candidates = append(candidates, filepath.Join(base, revision.Name(), "claude.app", "Contents", "MacOS"))
			}
		}
		for _, dir := range candidates {
			if isExecutableFile(filepath.Join(dir, "claude")) {
				dirs = append(dirs, dir)
			}
		}
	}
	return dirs
}

func desktopVersionParts(version string) []int {
	parts := strings.Split(version, ".")
	if len(parts) != 3 {
		return nil
	}
	values := make([]int, 3)
	for i, part := range parts {
		if part == "" || strings.IndexFunc(part, func(r rune) bool { return r < '0' || r > '9' }) >= 0 {
			return nil
		}
		value, err := strconv.Atoi(part)
		if err != nil {
			return nil
		}
		values[i] = value
	}
	return values
}
