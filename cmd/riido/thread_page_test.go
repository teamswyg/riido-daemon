package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/teamswyg/riido-daemon/internal/userapi"
)

func TestPageBindsScopeAndPrefix(t *testing.T) {
	makeList := func(id string) *userapi.ThreadList {
		return &userapi.ThreadList{RetainedHistory: userapi.RetainedHistory{TaskID: id}, Threads: []userapi.ThreadSummary{{MessageCount: 1}, {MessageCount: 2}}}
	}
	p := makeList("a")
	next, ok := pageHistory(p, 0, 1, "")
	if !ok || next == "" || len(p.Threads) != 1 || p.ProjectionComplete {
		t.Fatal(p)
	}
	two := makeList("a")
	if tail, ok := pageHistory(two, 1, 1, next); !ok || tail != "" || two.Threads[0].MessageCount != 2 {
		t.Fatal(two)
	}
	changed := makeList("a")
	changed.Threads[0].MessageCount++
	for _, q := range []*userapi.ThreadList{changed, makeList("b")} {
		if _, ok := pageHistory(q, 1, 1, next); ok {
			t.Fatal("cursor accepted")
		}
	}
}

func readPageFixture(t *testing.T, body, id string, page userapi.ThreadPage) (any, error) {
	t.Helper()
	s, _ := threadCLIService(t, body, 200)
	return s.ThreadPage(t.Context(), "workspace-one", "task-one", "", id, page)
}

func TestStreamOverAggregateLimit(t *testing.T) {
	// 17 MiB across 17 messages: the retained collection exceeds the unpaged limit.
	var messages []string
	text := strings.Repeat("a", 1<<20)
	for i := range 17 {
		messages = append(messages, fmt.Sprintf(`{"message_id":"m%d","role":"agent","body":"%s"}`, i, text))
	}
	body := threadCLIHistory[:strings.Index(threadCLIHistory, `[{"message_id"`)+1] + strings.Join(messages, ",") + `]}]}`
	page := userapi.ThreadPage{Limit: 20}
	result, err := readPageFixture(t, body, "", page)
	if err != nil || result.(*userapi.ThreadList).Threads[0].MessageCount != 17 {
		t.Fatalf("list: %v", err)
	}
	first, err := readPageFixture(t, body, "thread-one", page)
	if err != nil {
		t.Fatal(err)
	}
	one := first.(*userapi.ThreadShow)
	page.Cursor = one.NextCursor
	page.Offset = len(one.Thread.Messages)
	if page.Cursor == "" || page.Offset == 0 || page.Offset >= 17 || one.ProjectionComplete {
		t.Fatal("missing next page")
	}
	second, err := readPageFixture(t, body, "thread-one", page)
	if err != nil {
		t.Fatal(err)
	}
	two := second.(*userapi.ThreadShow)
	if two.NextCursor != "" || page.Offset+len(two.Thread.Messages) != 17 || two.Thread.Messages[0].MessageID != fmt.Sprintf("m%d", page.Offset) {
		t.Fatal("wrong page")
	}
}

func TestStreamRejectsChangedPrefixAndInvalidSuffix(t *testing.T) {
	before, _, ok := strings.Cut(threadCLIHistory, `[{"message_id"`)
	if !ok {
		t.Fatal("fixture")
	}
	prefix := before + `[{"message_id":"one","role":"user"},`
	suffix := `]}]}`
	good := prefix + `{"message_id":"two","role":"agent"}` + suffix
	page := userapi.ThreadPage{Limit: 1}
	first, err := readPageFixture(t, good, "thread-one", page)
	if err != nil {
		t.Fatal(err)
	}
	cursor := first.(*userapi.ThreadShow).NextCursor
	if cursor == "" {
		t.Fatal("no cursor")
	}
	_, err = readPageFixture(t, strings.Replace(good, `"one"`, `"changed"`, 1), "thread-one", userapi.ThreadPage{Limit: 1, Offset: 1, Cursor: cursor})
	if !errors.Is(err, userapi.ErrThreadCursor) {
		t.Fatalf("prefix mismatch: %v", err)
	}
	for _, raw := range []string{
		prefix + `{"message_id":"one","role":"agent"}` + suffix,
		prefix + `{"message_id":"two","role":"agent","role":"agent"}` + suffix,
		prefix + `{"message_id":"two","Role":"agent"}` + suffix,
		prefix + `{"message_id":"two","role":"agent","body":null}` + suffix,
		strings.Replace(good, `"threads":`, `"threads":[],"threads":`, 1),
		strings.Replace(good, `"messages":`, `"messages":[],"messages":`, 1),
		good + "{}",
	} {
		if got, err := readPageFixture(t, raw, "thread-one", page); got != nil || err == nil {
			t.Fatal("invalid response exposed")
		}
	}
}

func TestThreadReadPageMetadata(t *testing.T) {
	// List pages count retained threads. Detail pages count messages, including those streamed past this page.
	prefix, _, _ := strings.Cut(threadCLIHistory, `[{"message_id"`)
	body := prefix + `[{"message_id":"first","role":"user"},{"message_id":"second","role":"agent"}]}]}`
	for _, id := range []string{"", "thread-one"} {
		raw := body
		if id == "" {
			_, entry, _ := strings.Cut(body, `"threads":[`)
			raw = strings.TrimSuffix(body, `]}`) + "," + strings.ReplaceAll(entry, `thread-one`, `thread-two`)
		}
		cursor := ""
		for index := range 2 {
			page := userapi.ThreadPage{Offset: index, Limit: 1, Cursor: cursor}
			result, err := readPageFixture(t, raw, id, page)
			if err != nil {
				t.Fatal(err)
			}
			next, ok := pageHistory(result, index, 1, cursor)
			if !ok || (index == 0) != (next != "") {
				t.Fatalf("invalid page %d for %q", index, id)
			}
			b, err := json.Marshal(result)
			var h struct {
				Total     int
				Cursor    *string
				FetchedAt time.Time `json:"fetched_at"`
				Next      string    `json:"next_cursor"`
				Legacy    string    `json:"nextCursor"`
			}
			if err != nil || json.Unmarshal(b, &h) != nil || h.Total != 2 || h.Cursor == nil || *h.Cursor != cursor || h.Next != next || h.Legacy != next || h.FetchedAt.IsZero() {
				t.Errorf("invalid metadata: %#v", h)
			}
			cursor = next
		}
	}
}
