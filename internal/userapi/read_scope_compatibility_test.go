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
