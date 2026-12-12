package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/teamswyg/riido-daemon/internal/cliinstallation"
	"github.com/teamswyg/riido-daemon/internal/cliui"
)

// Exercise all static topics without running the commands in the examples.
func TestHelpKeepsInstalledChannel(t *testing.T) {
	original := currentInstallChannel
	t.Cleanup(func() { currentInstallChannel = original })
	for _, channel := range []string{cliinstallation.ChannelStaging, ""} {
		currentInstallChannel = func() string { return channel }
		exe := cliinstallation.CommandName(channel)
		for _, width := range []int{32, 116} {
			term := cliui.Terminal{Interactive: true, Width: width}
			var buf bytes.Buffer
			check := func(topic, expected string) {
				t.Helper()
				s := buf.String()
				buf.Reset()
				wrong := channel == cliinstallation.ChannelStaging && strings.Contains(s, "riido ")
				if wrong || !strings.Contains(s, exe+" "+expected) || strings.Contains(s, "riido-staging-staging") {
					t.Fatalf("%s: want %s at width %d\n%s", topic, exe, width, s)
				}
			}
			if err := runHome(&buf, term, ""); err != nil {
				t.Fatal(err)
			}
			if width == 32 && !strings.Contains(buf.String(), "  "+exe+" auth login\n    브라우저로 로그인\n") {
				t.Fatalf("narrow home layout:\n%s", buf.String())
			}
			check("home", "auth login")
			printFriendlyHelp(&buf, term)
			check("root", "auth login")
			printAllHelp(&buf, term)
			check("all", "auth login")
			printCommandHelp(&buf, term, commandHelpCatalog["completion"])
			if channel == cliinstallation.ChannelStaging {
				if strings.Contains(buf.String(), ".zshrc") || !strings.Contains(buf.String(), "운영 명령 riido에만") {
					t.Fatal("staging must not suggest setting up production completion")
				}
			} else if !strings.Contains(buf.String(), ".zshrc") {
				t.Fatal("missing production completion example")
			}
			buf.Reset()
			for name, topic := range commandHelpCatalog {
				printCommandHelp(&buf, term, topic)
				check(name, name)
				for _, sub := range topic.subs {
					printSubcommandHelp(&buf, term, topic, sub)
					check(name+" "+sub.name, name+" "+sub.name)
				}
			}
		}
		var plain bytes.Buffer
		if err := runHelp(&plain, []string{"auth", "login"}); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(plain.String(), "riido auth login") || strings.Contains(plain.String(), "riido-staging auth") {
			t.Fatalf("piped help changed: %s", plain.String())
		}
	}
}
