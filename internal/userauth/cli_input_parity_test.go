package userauth

import (
	"fmt"
	"strings"
	"testing"
)

func TestMeetingInputParity(t *testing.T) {
	name, text, url := strings.Repeat("x", 4097), strings.Repeat("y", 65537), "https://example.org/"+strings.Repeat("z", 8193)
	link := MeetingChange{Action: "ADD_LINK", WorkspaceID: "w", TeamID: "t", MeetingID: "m", URL: &url, Name: &name, Description: &text}
	if !link.Valid() {
		t.Fatal("link")
	}
	url = "file:///etc/hosts"
	if link.Valid() {
		t.Fatal("unsafe link")
	}
	q := MeetingEdit{Action: "RENAME", WorkspaceID: "w", TeamID: "t", MeetingID: "m", Title: name, Description: &text, Location: &text, ExpectedUpdatedAt: "2026-12-23T01:00:00Z"}
	if !q.Valid() {
		t.Fatal("meeting")
	}
}

func TestRelationInputParity(t *testing.T) {
	for _, key := range []string{"addLabelIds", "removeLabelIds", "addMemberIds", "removeMemberIds"} {
		ids := make([]any, 257)
		for i := range ids {
			ids[i] = fmt.Sprintf("id-%d", i)
		}
		q := ProjectChange{Action: "UPDATE", Attributes: map[string]any{key: ids}}
		if !q.validRelationDeltas() {
			t.Fatal(key)
		}
		ids[256] = ids[0]
		if q.validRelationDeltas() {
			t.Fatal("duplicate", key)
		}
	}
}
