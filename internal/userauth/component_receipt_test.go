package userauth

import (
	"context"
	"encoding/json"
	"testing"
)

func TestComponentReceiptLinksOnlyConfirmedMetadata(t *testing.T) {
	ctx, r := WithComponentReceipt(context.Background(), true)
	ext := map[string]string{"riidoDocument": "full"}
	payload := map[string]any{"extensions": ext}
	if got := requestComponentReceipt(ctx, WorkChange{Action: "UPDATE"}, payload); got != r || ext["riidoDocument"] != "full" || ext["riidoComponent"] != "full" {
		t.Fatalf("lost extension %#v", payload)
	}
	item := map[string]any{"componentId": "id", "componentType": "task", "title": "task", "keyNumber": "RD-1", "branchName": "RD-1-task", "updated_fields": []string{"title"}, "workId": "wrong"}
	raw, _ := json.Marshal(map[string]any{"extensions": map[string]any{"riidoComponent": item}})
	out := map[string]any{"workId": "id"}
	r.capture(raw, "other")
	if r.AddTo(out) || out["componentId"] != nil || out["componentDataWarning"] == nil {
		t.Fatal(out)
	}
	r.capture(raw, "id")
	if !r.AddTo(out) || out["componentId"] != "id" || out["workId"] != "id" || out["keyNumber"] != "RD-1" || out["branchName"] != "RD-1-task" {
		t.Fatal(out)
	}
	r.capture(raw, "wrong")
	if r.AddTo(map[string]any{}) {
		t.Fatal("reused stale receipt")
	}
}
