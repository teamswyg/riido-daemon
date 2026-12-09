package detectutil

import (
	"os/exec"
	"path/filepath"
	"strings"
)

func pathExecutableCandidates(name string) []string {
	collector := newCandidateCollector()
	if path, err := exec.LookPath(name); err == nil {
		collector.add(path)
	}
	if strings.ContainsAny(name, `/\`) {
		return collector.values
	}
	for _, dir := range augmentedSearchDirs() {
		if dir == "" {
			dir = "."
		}
		addExecutableCandidatesFromDir(&collector, dir, name)
	}
	return standaloneBeforeDesktopApps(name, collector.values)
}

// A desktop helper on PATH (including a symlink to it) is still a fallback.
// Explicit overrides bypass this ordering in ResolveExecutableCandidates.
func standaloneBeforeDesktopApps(name string, candidates []string) []string {
	if name != "codex" && name != "claude" {
		return candidates
	}
	var standalone, bundled []string
	for _, candidate := range candidates {
		resolved, err := filepath.EvalSymlinks(candidate)
		if err != nil {
			resolved = candidate
		}
		resolved = filepath.ToSlash(resolved)
		isBundle := name == "codex" && (strings.Contains(resolved, "/ChatGPT.app/Contents/") || strings.Contains(resolved, "/Codex.app/Contents/")) ||
			name == "claude" && strings.Contains(resolved, "/Library/Application Support/Claude/claude-code/")
		if isBundle {
			bundled = append(bundled, candidate)
		} else {
			standalone = append(standalone, candidate)
		}
	}
	return append(standalone, bundled...)
}

func addExecutableCandidatesFromDir(collector *candidateCollector, dir, name string) {
	for _, candidateName := range executableNames(name) {
		path := filepath.Join(dir, candidateName)
		if isExecutableFile(path) {
			collector.add(path)
		}
	}
}

type candidateCollector struct {
	values []string
	seen   map[string]struct{}
}

func newCandidateCollector() candidateCollector {
	return candidateCollector{seen: map[string]struct{}{}}
}

func (c *candidateCollector) add(path string) {
	if path == "" {
		return
	}
	key := filepath.Clean(path)
	if _, ok := c.seen[key]; ok {
		return
	}
	c.seen[key] = struct{}{}
	c.values = append(c.values, path)
}
