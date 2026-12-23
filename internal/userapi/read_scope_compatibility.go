package userapi

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
)

// Only retry known read-only selections with optional metadata.
// Never downgrade on partial data, authorization errors or transport failures.
func previousScopeSelection(res *http.Response, query string) string {
	options := strings.HasPrefix(query, "query RiidoCLIWorkOptions(") && strings.Contains(query, "nextPage sourceCount ")
	meeting := query == meetingScopeQuery || query == meetingScopeOmittedQuery
	switch query {
	case workQuery, workV2Query, templateReferenceV2Query, templateEditReferenceV2Query:
	case meetingScopeQuery, meetingScopeOmittedQuery:
	case readScopeQuery, readScopeV2Query, readScopeCommentsQuery, readScopeCommentsV2Query:
	default:
		if !options {
			return ""
		}
	}
	if res == nil || res.StatusCode != http.StatusUnprocessableEntity || res.Body == nil {
		return ""
	}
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
		switch query {
		case templateReferenceV2Query, templateEditReferenceV2Query:
			if e.Message != `Cannot query field "isTemplate" on type "ComponentP01CLIWorkReference".` {
				return ""
			}
			continue
		case workQuery, workV2Query:
			switch e.Message {
			case `Cannot query field "dueOffsetDays" on type "ComponentP06ComponentDetail".`,
				`Cannot query field "templateParticipantPreset" on type "ComponentP06ComponentDetail".`,
				`Cannot query field "templateParticipantIds" on type "ComponentP06ComponentDetail".`:
				continue
			default:
				return ""
			}
		}
		if options {
			switch e.Message {
			case `Cannot query field "sourceCount" on type "CLIWorkOptionsPage".`:
			case `Cannot query field "labelRows" on type "CLIWorkOptionsPage".`:
				if !strings.Contains(query, " labelRows ") {
					return ""
				}
			case `Cannot query field "memberCount" on type "CLIWorkOption".`, `Cannot query field "activeMemberCount" on type "CLIWorkOption".`:
				if !strings.Contains(query, " memberCount activeMemberCount") {
					return ""
				}
			default:
				return ""
			}
			continue
		}
		if meeting {
			switch e.Message {
			case `Cannot query field "deletedAt" on type "RiidoReadMeetingDetails".`:
			case `Cannot query field "contentSameAsHTMLContent" on type "RiidoReadMeetingDocumentMetadata".`:
				if query != meetingScopeQuery {
					return ""
				}
			default:
				return ""
			}
			continue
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
	switch query {
	case templateReferenceV2Query, templateEditReferenceV2Query:
		return strings.Replace(query, " isTemplate}}", "}}", 1)
	case workQuery, workV2Query:
		return strings.Replace(query, "dueOffsetDays templateParticipantPreset templateParticipantIds ", "", 1)
	}
	if options {
		return strings.NewReplacer("sourceCount ", "", "labelRows ", "", " memberCount activeMemberCount", "").Replace(query)
	}
	if meeting {
		return strings.NewReplacer(meetingComparisonFields+" ", "", "details{id deletedAt createdAt", "details{id createdAt").Replace(query)
	}
	return strings.NewReplacer("document{id tiptapDocumentId} ", "", "parentCommentId total limit", "parentCommentId limit").Replace(query)
}
