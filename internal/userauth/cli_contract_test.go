package userauth

import "testing"

func TestComponentResultPreservesFalseAndZero(t *testing.T) {
	for _, entry := range []struct {
		action, fields, key string
		want                any
	}{
		{"UPDATE", `"title":"a","updated_fields":["score"],"component_priority_id":"row","score":0`, "score", float64(0)},
		{"RESTORE", `"archived":false`, "archived", false},
		{"ARCHIVE", `"archived":true`, "archived", true},
	} {
		r := ComponentReceipt{action: entry.action}
		raw := []byte(`{"extensions":{"riidoComponent":{"componentId":"id","componentType":"task",` + entry.fields + `}}}`)
		r.capture(raw, "id")
		out := map[string]any{}
		if !r.AddTo(out) || out[entry.key] != entry.want {
			t.Fatal(out)
		}
		r.capture(raw, "other")
		if r.AddTo(map[string]any{}) {
			t.Fatal("wrong target")
		}
	}
}
