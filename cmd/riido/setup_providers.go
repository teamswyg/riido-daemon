package main

type setupProvider struct {
	label, guide, winget, brew, npm string
	cask                            bool
}

var setupProviders = map[string]setupProvider{
	"claude":        {label: "Claude Code", guide: "https://code.claude.com/docs/en/setup", winget: "Anthropic.ClaudeCode", brew: "claude-code", cask: true, npm: "@anthropic-ai/claude-code@latest"},
	"codex":         {label: "Codex", guide: "https://github.com/openai/codex#installing-and-running-codex-cli", brew: "codex", cask: true, npm: "@openai/codex"},
	"gemini":        {label: "Gemini CLI", guide: "https://github.com/google-gemini/gemini-cli#installation", brew: "gemini-cli", npm: "@google/gemini-cli"},
	"copilot":       {label: "GitHub Copilot CLI", guide: "https://github.com/github/copilot-cli#installation", winget: "GitHub.Copilot", brew: "copilot-cli", npm: "@github/copilot"},
	"openclaw":      {label: "OpenClaw", guide: "https://github.com/openclaw/openclaw#install"},
	"cursor":        {label: "Cursor Agent", guide: "https://cursor.com/cli"},
	"muse":          {label: "Muse Code (Riido Desktop)", guide: "https://dev.meta.ai/docs/muse-code"},
	"gemini_google": {label: "Gemini (Riido Desktop)", guide: "https://antigravity.google/docs/ide/extensions/acp/"},
	"antigravity":   {label: "Google Antigravity", guide: "https://antigravity.google/docs/getting-started/?tab=cli"},
}

func setupInstallCommand(platform, provider string, lookPath func(string) (string, error)) []string {
	p := setupProviders[provider]
	if platform == "windows" {
		if _, err := lookPath("winget"); p.winget != "" && err == nil {
			return []string{"winget", "install", "--id", p.winget, "--exact", "--source", "winget"}
		}
		return nil
	}
	if platform == "darwin" && p.brew != "" {
		if _, err := lookPath("brew"); err == nil {
			if p.cask {
				return []string{"brew", "install", "--cask", p.brew}
			}
			return []string{"brew", "install", p.brew}
		}
	}
	if p.npm != "" {
		if _, err := lookPath("npm"); err == nil {
			return []string{"npm", "install", "-g", p.npm}
		}
	}
	return nil
}
