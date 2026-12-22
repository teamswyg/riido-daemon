package userauth

import (
	"html"
	"strings"
	"unicode/utf8"
)

var (
	mentionText       = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")
	mentionLineBreaks = strings.NewReplacer(
		"\r\n", "\n", "\r", "\n", "\v", "\n", "\f", "\n",
		"\x1c", "\n", "\x1d", "\n", "\x1e", "\n", "\u0085", "\n", "\u2028", "\n", "\u2029", "\n",
	)
)

// Mirror the monolith's cliAgentMentionBody for preview and confirmation.
// The server compares the exact body on retries, so old requests retain
// their original escaping. The opaque request key is never normalized.
func (in AgentExecution) validMention() bool {
	if len(in.Key) > 128 || !utf8.ValidString(in.Key) || strings.ContainsRune(in.Key, 0) || strings.TrimSpace(in.Key) == "" {
		return false
	}
	label := in.AgentName
	if label == "" {
		label = "Agent"
	}
	instruction := in.Message
	escapeText := html.EscapeString
	if len(instruction) > 16000 {
		instruction = mentionLineBreaks.Replace(instruction)
		escapeText = mentionText.Replace
	}
	mention := `<span data-type="agent-mention" data-mention-kind="agent" data-mention-id="` + html.EscapeString(in.AgentID) + `">@` + escapeText(label) + `</span> `
	size := len(mention)
	for line := range strings.SplitSeq(strings.ReplaceAll(strings.TrimSpace(instruction), "\r\n", "\n"), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		if len(line) > 128<<10 {
			return false
		}
		size += len("<p></p>") + len(escapeText(line))
		if size > 128<<10 {
			return false
		}
	}
	return size > len(mention)
}
