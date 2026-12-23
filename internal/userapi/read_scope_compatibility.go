package userapi

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
)

// Only these four read-only queries acquired optional metadata together.
// Never downgrade on partial data, authorization errors or transport failures.
func previousScopeSelection(res *http.Response, query string) string {
	switch query {
	case readScopeQuery, readScopeV2Query, readScopeCommentsQuery, readScopeCommentsV2Query:
	default:
		return ""
	}
	if res == nil || res.StatusCode != http.StatusUnprocessableEntity || res.Body == nil {
		return ""
	}
	defer func() { res.Body.Close(); res.Body = http.NoBody }()
	raw, err := io.ReadAll(io.LimitReader(res.Body, maxBodyBytes+1))
	var reply struct {
		Data   json.RawMessage
		Errors []struct {
			Message    string
			Extensions struct{ Code string }
		}
	}
	if err != nil || len(raw) > maxBodyBytes || json.Unmarshal(raw, &reply) != nil || len(reply.Errors) == 0 || len(reply.Data) > 0 && string(reply.Data) != "null" {
		return ""
	}
	for _, e := range reply.Errors {
		if e.Extensions.Code != "GRAPHQL_VALIDATION_FAILED" {
			return ""
		}
		switch e.Message {
		case `Cannot query field "document" on type "RiidoReadWorkDetails".`:
			if !strings.Contains(query, "document{id tiptapDocumentId}") {
				return ""
			}
		case `Cannot query field "total" on type "RiidoReadCommentPage".`:
		default:
			return ""
		}
	}
	return strings.NewReplacer("document{id tiptapDocumentId} ", "", "parentCommentId total limit", "parentCommentId limit").Replace(query)
}
