package codex

import (
	"strings"
	"testing"

	"github.com/teamswyg/riido-daemon/internal/workdir"
)

func TestSharedWriterCarriesCurrentRuntimeInstructionsInQueueInput(t *testing.T) {
	section := (workdir.RuntimeConfig{Provider: "codex", Identity: "current agent", HardRules: []string{"Report actual progress"}, Workflow: "quick-create"}).Instructions()
	d, io := sharedFixtureWithPrompt(t, "continue\n\n"+section)
	_, _, err := d.OnRaw(t.Context(), makeResponse(4, map[string]any{"data": []any{}}), io)
	if err != nil {
		t.Fatal(err)
	}
	assertSharedMethod(t, io, "thread/queue/list")
	_, _, err = d.OnRaw(t.Context(), makeResponse(5, map[string]any{"data": []any{}}), io)
	if err != nil {
		t.Fatal(err)
	}
	frame := assertSharedMethod(t, io, "thread/queue/add")
	params := frame["params"].(map[string]any)
	input := params["input"].([]any)[0].(map[string]any)["text"].(string)
	if strings.Count(input, section) != 1 || !strings.Contains(input, "preserve the current Codex app permissions and approval settings") {
		t.Fatalf("queue input lost runtime instructions or owner boundary: %q", input)
	}
	if _, ok := params["developerInstructions"]; ok {
		t.Fatal("shared task must not replace owner system instructions")
	}
}
