package standalonecli

import (
	"testing"

	"github.com/teamswyg/riido-daemon/internal/userauth"
)

func TestPriorityDefinitionBindsSelectedRow(t *testing.T) {
	const row = `{"id":"row","priority":{"id":"def"}}`
	build := func(r string) []byte { return []byte(`{"componentId":"task","priorities":[` + r + `]}`) }
	if def, e := priorityDefinition(build(row), "task", "row"); def != "def" || e != nil {
		t.Fatal(def, e)
	}
	for _, other := range []string{"", row + "," + row, row + `,{"id":"second","priority":{"id":"def"}}`, `{"id":"row","priority":null}`} {
		if _, e := priorityDefinition(build(other), "task", "row"); e == nil {
			t.Fatal(other)
		}
	}
	if _, e := priorityDefinition(build(row), "other", "row"); e == nil {
		t.Fatal("wrong component")
	}
}

func TestBatchReceiptsDoNotInventValues(t *testing.T) {
	id := "priority"
	ch := userauth.WorkChange{Action: "UPDATE", WorkFields: userauth.WorkFields{PriorityID: &id}}
	var fresh, old, archive WorkBatchItem
	fresh.addSavedFields(ch, map[string]any{"component_priority_id": "r", "score": float64(0)})
	if fresh.ComponentPriorityID != "r" || fresh.Score == nil || *fresh.Score != 0 || fresh.RelationDataWarning != "" {
		t.Fatal(fresh)
	}
	old.addSavedFields(ch, nil)
	if old.ComponentDataWarning == "" || old.Score != nil {
		t.Fatal(old)
	}
	archive.addSavedFields(userauth.WorkChange{Action: "ARCHIVE"}, map[string]any{"component_type": "task", "archived": true})
	if archive.ComponentType != "task" || archive.Archived == nil || !*archive.Archived {
		t.Fatal(archive)
	}
}
