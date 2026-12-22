package userapi

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestParityReadShapes(t *testing.T) {
	for _, test := range []struct{ query, field string }{
		{whoamiQuery, "language"},
		{intakeGetQuery, "startDate"},
		{intakeGetQuery, "importance"},
		{intakeListQuery, "closedAt"},
		{commentsQuery, "agentIds"},
		{repliesQuery, "authorIds"},
		{commentsQuery, "notificationSubscribed"},
		{commentsQuery, "workspaceAuthor"},
		{workQuery, "cancellationReason"},
	} {
		if !strings.Contains(test.query, test.field) {
			t.Errorf("missing %s", test.field)
		}
	}
	var c Comment
	if err := json.Unmarshal([]byte(`{"id":"c","body":"ok","reactions":[{"emoji":"X","count":2,"authorIds":["u"],"agentIds":["a"]}],"notificationSubscribed":true}`), &c); err != nil {
		t.Fatal(err)
	}
	out, _ := json.Marshal(c)
	for _, k := range []string{"authorIds", "agentIds", "notificationSubscribed"} {
		if !strings.Contains(string(out), k) {
			t.Fatal(string(out))
		}
	}
}
