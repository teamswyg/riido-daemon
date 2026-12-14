package cliui

import (
	"strings"
	"testing"
)

func TestDecisionSignals(t *testing.T) {
	for _, c := range []struct{ name, glyph, dark, light string }{
		{"info", "i", "165;157;251", "128;117;250"}, {"next", "›", "165;157;251", "128;117;250"}, {"prompt", "?", "165;157;251", "128;117;250"}, {"waiting", "…", "165;157;251", "128;117;250"}, {"warning", "!", "255;185;0", "255;185;0"}, {"destructive", "!", "255;100;103", "251;44;54"}, {"failed", "✗", "255;100;103", "251;44;54"}, {"cancelled", "–", "202;213;226", "98;116;142"}, {"done", "✓", "123;241;168", "0;166;62"},
	} {
		if Plain.ApprovalSignal(c.name) != c.glyph {
			t.Error(c.name)
		}
		for bg, rgb := range map[string]string{"dark": c.dark, "light": c.light} {
			term := Terminal{Color: true, TrueColor: true, Background: bg}
			got := term.ApprovalSignal(c.name)
			if StripANSI(got) != c.glyph || !strings.Contains(got, "38;2;"+rgb+"m") {
				t.Error(c.name, bg)
			}
		}
	}
}
