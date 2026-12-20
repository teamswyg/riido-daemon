package clicompletion

import (
	_ "embed"
	"strings"
)

//go:embed scripts/riido.bash
var bashScript string

//go:embed scripts/_riido
var zshScript string

//go:embed scripts/riido.fish
var fishScript string

//go:embed scripts/riido.ps1
var powershellScript string

func Script(shell string, staging bool) (string, bool) {
	var script string
	switch shell {
	case "bash":
		script = bashScript
	case "zsh":
		script = zshScript
	case "fish":
		script = fishScript
	case "powershell":
		script = powershellScript
	default:
		return "", false
	}
	if staging {
		// Keep shell function names distinct and valid in Bash. Only rewrite
		// embedded scripts, never executable paths or the user's command line.
		script = strings.NewReplacer("_riido", "_riido_staging", "riido", "riido-staging").Replace(script)
	}
	return script, true
}
