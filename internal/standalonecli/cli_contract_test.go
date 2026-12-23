package standalonecli

import "testing"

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
