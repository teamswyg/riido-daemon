package userapi

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestPreviousContextSchema(t *testing.T) {
	const problem = `{"message":"Cannot query field \"total\" on type \"RiidoReadCommentPage\".","extensions":{"code":"GRAPHQL_VALIDATION_FAILED"}}`
	for _, q := range []string{readScopeQuery, readScopeV2Query, readScopeCommentsQuery, readScopeCommentsV2Query} {
		for _, tc := range []struct {
			body  string
			retry bool
		}{
			{`{"errors":[` + problem + `]}`, true},
			{`{"data":{},"errors":[` + problem + `]}`, false},
			{`{"errors":[` + problem + `,{}]}`, false},
			{strings.Replace(`{"errors":[`+problem+`]}`, "total", "private", 1), false},
		} {
			calls := 0
			r := Reader{Endpoint: "https://api.example/graphql", Client: doerFunc(func(_ context.Context, req *http.Request) (*http.Response, error) {
				calls++
				var b struct {
					Query     string
					Variables map[string]string
				}
				if json.NewDecoder(req.Body).Decode(&b) != nil || b.Variables["componentId"] != "work" {
					t.Fatal("scope changed")
				}
				if calls == 1 {
					return response(422, tc.body), nil
				}
				if calls > 2 || strings.Contains(b.Query, "document{id tiptap") || strings.Contains(b.Query, " total limit") {
					t.Fatal("unsafe retry")
				}
				return response(200, `{"data":{"ok":true}}`), nil
			})}
			var result struct{ OK bool }
			err := r.read(context.Background(), q, map[string]string{"componentId": "work"}, &result)
			if (err == nil) != tc.retry || result.OK != tc.retry || calls > 1 && !tc.retry {
				t.Fatal("unexpected fallback", calls, err)
			}
		}
	}
}

func TestPreviousMeetingSchema(t *testing.T) {
	const deleted = `{"message":"Cannot query field \"deletedAt\" on type \"RiidoReadMeetingDetails\".","extensions":{"code":"GRAPHQL_VALIDATION_FAILED"}}`
	const compare = `{"message":"Cannot query field \"contentSameAsHTMLContent\" on type \"RiidoReadMeetingDocumentMetadata\".","extensions":{"code":"GRAPHQL_VALIDATION_FAILED"}}`
	for _, tc := range []struct {
		omit  bool
		body  string
		retry bool
	}{
		{false, `{"errors":[` + deleted + "," + compare + `]}`, true},
		{false, `{"errors":[` + compare + `]}`, true},
		{true, `{"errors":[` + deleted + `]}`, true},
		{true, `{"errors":[` + compare + `]}`, false},
		{false, `{"data":{},"errors":[` + deleted + `]}`, false},
		{false, `{"errors":[` + deleted + `,{"extensions":{"code":"FORBIDDEN"}}]}`, false},
		{false, `{"errors":[` + strings.Replace(deleted, "deletedAt", "private", 1) + `]}`, false},
	} {
		calls := 0
		r := Reader{Endpoint: "https://api.example/graphql", Client: doerFunc(func(_ context.Context, req *http.Request) (*http.Response, error) {
			calls++
			var q struct {
				Query     string
				Variables MeetingReadRequest
			}
			if json.NewDecoder(req.Body).Decode(&q) != nil || q.Variables.MeetingID != "meeting-one" || q.Variables.TeamID != "team-one" || strings.Contains(q.Query, "contentChars") != tc.omit {
				t.Fatal("scope changed")
			}
			if calls == 1 {
				if !strings.Contains(q.Query, "deletedAt") || strings.Contains(q.Query, "contentSameAsHTMLContent") == tc.omit {
					t.Error("new fields missing")
				}
				return response(422, tc.body), nil
			}
			if calls > 2 || strings.Contains(q.Query, "deletedAt") || strings.Contains(q.Query, "contentSameAsHTMLContent") || strings.Contains(q.Query, "documentMetadata") != tc.omit {
				t.Fatal("unsafe rollback")
			}
			return response(422, tc.body), nil
		})}
		_, err := r.Meeting(context.Background(), MeetingReadRequest{MeetingID: "meeting-one", TeamID: "team-one", BoardLimit: 10, OmitBody: tc.omit})
		if err == nil || (calls == 2) != tc.retry {
			t.Errorf("calls=%d err=%v body=%s", calls, err, tc.body)
		}
	}
}

func TestMeetingComparisonRejectsIncompleteOrChangedDocument(t *testing.T) {
	yes, no := true, false
	tip := "tip"
	good := &ReadBodyPage{Status: "available", Complete: &yes}
	partial := &ReadBodyPage{Status: "available", Complete: &no}
	for _, tc := range []struct {
		body, alternate *ReadBodyPage
		id              string
		want            bool
	}{
		{good, nil, "doc", true}, {partial, nil, "doc", false}, {good, partial, "doc", false}, {good, nil, "other", false}, {nil, nil, "doc", false},
	} {
		m := ReadMeeting{Document: &MeetingDocument{ID: tc.id, TiptapDocumentID: &tip}, Body: tc.body, AlternateBody: tc.alternate, DocumentMetadata: &meetingDocumentMetadata{ID: "doc", TiptapDocumentID: &tip, ContentSameAsHTMLContent: &yes}}
		m.ApplyDocumentComparison()
		if m.DocumentMetadata != nil || m.Document.ContentSameAsHTMLContent != tc.want {
			t.Fatalf("result=%+v", m.Document)
		}
	}
}
