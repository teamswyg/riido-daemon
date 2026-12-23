package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
)

type readSelection struct {
	url                       string
	active, compact, omitBody bool
	known                     string
	include                   []string
	comments, budget          int
	limitComments             bool
}

func selectionUsage() *contextcli.CLIError {
	return contextcli.Fail(contextcli.CodeUsage, "JSON 조회 조건과 digest를 확인하세요", "--json을 사용하고 --help에서 선택할 수 있는 항목과 범위를 확인하세요")
}

func readSelectionArgs(a contextcli.Args) (readSelection, bool) {
	s := readSelection{omitBody: a.Value("--include-body") == "false", known: a.Value("--known-digest"), compact: a.Value("--view") == "compact"}
	s.active = a.Bool("--digest") || a.HasValue("--known-digest") || a.HasValue("--include") || a.HasValue("--comments-limit") || a.HasValue("--budget-chars") || a.HasValue("--view")
	if s.active && !a.JSON || a.HasValue("--view") && !s.compact && a.Value("--view") != "full" {
		return s, false
	}
	if a.HasValue("--known-digest") {
		if b, err := hex.DecodeString(s.known); err != nil || len(b) != sha256.Size {
			return s, false
		}
		s.known = strings.ToLower(s.known)
	}
	if a.HasValue("--include") {
		for item := range strings.SplitSeq(a.Value("--include"), ",") {
			if !slices.Contains([]string{"detail", "body", "relations", "comments", "repositories"}, item) || slices.Contains(s.include, item) {
				return s, false
			}
			s.include = append(s.include, item)
		}
	}
	if a.HasValue("--comments-limit") {
		n, e := strconv.Atoi(a.Value("--comments-limit"))
		if e != nil || n < 0 || n > 100 || !s.includes("comments") {
			return s, false
		}
		s.comments = n
		s.limitComments = true
	}
	if a.HasValue("--budget-chars") {
		n, e := strconv.Atoi(a.Value("--budget-chars"))
		if e != nil || n < 256 || n > 1000000 {
			return s, false
		}
		s.budget = n
	}
	return s, true
}

func (s readSelection) includes(key string) bool {
	return len(s.include) == 0 || slices.Contains(s.include, key)
}

func (s readSelection) selectContext(data map[string]any) bool {
	truncated := false
	incomplete := false
	if !s.includes("relations") {
		delete(data, "meetings")
	} else if len(s.include) > 0 {
		meetings, _ := data["meetings"].([]any)
		for _, v := range meetings {
			ref, _ := v.(map[string]any)
			delete(ref, "snapshot")
		}
	}
	works, _ := data["works"].([]any)
	selected := make([]any, 0, len(works))
	for _, row := range works {
		item, ok := row.(map[string]any)
		if !ok || !s.includes("relations") && item["id"] != data["rootId"] {
			continue
		}
		if len(s.include) > 0 {
			for k := range item {
				switch k {
				case "id", "kind", "teamId", "workspaceId", "summary", "partsStatus":
				case "body", "descriptionBody", "alternateBody", "contentPage":
					if !s.includes("body") {
						delete(item, k)
					}
				case "comments":
					if !s.includes("comments") {
						delete(item, k)
					}
				case "repositories":
					if !s.includes("relations") && !s.includes("repositories") {
						delete(item, k)
					}
				case "reasons", "links", "github", "figma", "origin":
					if !s.includes("relations") {
						delete(item, k)
					}
				default:
					if !s.includes("detail") {
						delete(item, k)
					}
				}
			}
		}

		page, _ := item["comments"].(map[string]any)
		if s.limitComments && page != nil && page["contentPage"] == nil {
			comments, _ := page["items"].([]any)
			if len(comments) > s.comments {
				page["items"] = comments[:s.comments]
				page["complete"], page["truncated"], page["status"] = false, true, "partial"
				page["nextPage"] = nil
				if s.comments > 0 {
					page["nextPage"] = 2
				}
				truncated = true
			}
			if item["id"] == data["rootId"] || len(comments) > s.comments {
				page["limit"] = s.comments
			}
		}
		addContextCommentMeta(page)
		if page != nil && page["complete"] != true {
			incomplete = true
		}
		if parts, ok := item["partsStatus"].([]any); ok {
			kept := parts[:0]
			for _, raw := range parts {
				part, _ := raw.(map[string]any)
				name, _ := part["name"].(string)
				keepRepository := name == "repositories" && s.includes("repositories")
				if !s.includes(contextPartSection(name)) && !keepRepository {
					continue
				}
				if name == "comments" && page != nil {
					part["status"], part["complete"] = page["status"], page["complete"]
				}
				if part["complete"] == false {
					incomplete = true
				}
				kept = append(kept, raw)
			}
			item["partsStatus"] = kept
		}
		for _, key := range []string{"body", "descriptionBody", "alternateBody", "contentPage"} {
			if part, ok := item[key].(map[string]any); ok && part["complete"] == false {
				incomplete = true
			}
		}
		selected = append(selected, item)
	}
	data["works"] = selected
	if len(s.include) == 0 {
		meetings, _ := data["meetings"].([]any)
		for _, raw := range meetings {
			meeting, _ := raw.(map[string]any)
			snapshot, _ := meeting["snapshot"].(map[string]any)
			board, _ := snapshot["board"].(map[string]any)
			if snapshot["status"] == "partial" || board["complete"] == false {
				incomplete = true
			}
		}
	}
	if len(s.include) > 0 || s.limitComments {
		data["status"] = "available"
		if incomplete {
			data["status"] = "partial"
		}
	}
	return truncated
}

func contextPartSection(name string) string {
	switch name {
	case "comments":
		return "comments"
	case "document", "document_alternate", "description", "body":
		return "body"
	case "links", "github", "repositories", "figma", "origin", "relations":
		return "relations"
	default:
		return "detail"
	}
}

func (s readSelection) project(kind string, raw any) (map[string]any, error) {
	b, err := json.Marshal(raw)
	if err != nil {
		return nil, err
	}
	var data map[string]any
	decoder := json.NewDecoder(bytes.NewReader(b))
	decoder.UseNumber()
	if err := decoder.Decode(&data); err != nil {
		return nil, err
	}
	truncated := false
	if kind == "context" {
		truncated = s.selectContext(data)
	}
	if s.compact {
		doc, _ := data["document"].(map[string]any)
		for k := range data {
			if kind == "backlog" && k == "url" || kind == "work" && s.omitBody && k == "description" {
				continue
			}
			if kind == "work" && k == "document" && doc["HTMLContent_omitted"] == true {
				continue
			}
			if !slices.Contains([]string{"workspaceId", "teamId", "id", "componentType", "keyNumber", "title", "isDone", "isArchived", "updatedAt", "endDate", "status", "urgent", "importance", "totalPriorityScore"}, k) {
				delete(data, k)
			}
		}
	}
	b, err = json.Marshal(data)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(append([]byte(kind+"\n"+strconv.Itoa(s.budget)+"\n"+strconv.FormatBool(truncated)+"\n"), b...))
	digest := hex.EncodeToString(sum[:])
	out := map[string]any{"digest": digest, "unchanged": digest == s.known}
	if s.url != "" && s.known != digest {
		out["url"] = s.url
	}
	if kind == "context" && (s.budget == 0 || s.budget >= 256) {
		return s.boundedContext(data, out, truncated), nil
	}
	if s.budget > 0 && utf8.RuneCount(b) > s.budget {
		truncated = true
		// A preview is marked separately and must never be consumed as complete JSON.
		if s.known != digest {
			out["preview"] = string([]rune(string(b))[:s.budget])
		}
	} else if s.known != digest {
		out[kind] = data
	}
	if truncated {
		out["truncated"] = true
	}
	return out, nil
}

func (c contextIO) selectedRead(env contextcli.Envelope, kind string, raw any, s readSelection) error {
	out, err := s.project(kind, raw)
	if err != nil {
		return err
	}
	out["mode"] = "user"
	out["live"] = true
	env.Data = out
	if kind == "context" {
		selected, _ := out["context"].(map[string]any)
		env.Warnings = slices.DeleteFunc(env.Warnings, func(w contextcli.Warning) bool {
			return w.Code == "CONTEXT_INCOMPLETE" && selected["status"] != "partial" || w.Code == "CONTENT_DEFERRED" && !s.includes("body") && !s.includes("comments")
		})
	}
	if out["truncated"] == true {
		env.Warnings = append(env.Warnings, contextcli.Warning{Code: "OUTPUT_TRUNCATED", Message: "출력 제한으로 일부만 표시했습니다. 전체 결과는 제한 없이 조회하세요."})
	}
	return c.succeed(true, env, nil)
}
