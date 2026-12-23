package main

import (
	"bytes"
	"encoding/json"
	"maps"
	"slices"
	"unicode/utf8"
)

// Keep complete sections whenever possible. The digest belongs to the original
// selection and budget, not to a cut in the middle of a JSON value.
func (s readSelection) boundedContext(data, out map[string]any, truncated bool) map[string]any {
	out["mode"], out["live"] = "user", true
	keys := []string{"detail", "body", "relations", "comments"}
	if slices.Contains(s.include, "repositories") && !s.includes("relations") {
		keys = append(keys, "repositories")
	}
	selected := []string{}
	for _, k := range keys {
		if s.includes(k) {
			selected = append(selected, k)
		}
	}
	omitted := []map[string]any{}
	commentsComplete := true
	if s.includes("comments") {
		commentsComplete = false
		works, _ := data["works"].([]any)
		for _, raw := range works {
			w, _ := raw.(map[string]any)
			if w["id"] != data["rootId"] {
				continue
			}
			c, _ := w["comments"].(map[string]any)
			commentsComplete = c["complete"] == true
		}
		out["comments_complete"] = commentsComplete
	}
	if out["unchanged"] == true {
		return out
	}
	out["component_id"] = data["rootId"]
	out["workspace_id"] = data["workspaceId"]
	out["team_id"] = data["teamId"]
	out["context"] = data
	size := func(v any) int {
		raw, err := json.Marshal(v)
		if err != nil {
			return s.budget + 1
		}
		return utf8.RuneCount(raw)
	}
	update := func() {
		out["sections"] = selected
		out["omitted"] = omitted
		out["complete"] = len(omitted) == 0 && commentsComplete && !truncated && data["status"] != "partial"
		if truncated || len(omitted) > 0 {
			out["truncated"] = true
		}
	}
	update()
	if s.budget == 0 || size(out) <= s.budget {
		return out
	}
	// Retain small sections even if an earlier large section cannot fit.
	raw, err := json.Marshal(data)
	if err != nil {
		return map[string]any{"complete": false, "truncated": true}
	}
	project := func(sections []string) map[string]any {
		if len(sections) == 0 {
			return nil
		}
		projection := map[string]any{}
		d := json.NewDecoder(bytes.NewReader(raw))
		d.UseNumber()
		if d.Decode(&projection) != nil {
			return nil
		}
		subset := s
		subset.include = sections
		subset.selectContext(projection)
		return projection
	}
	selected = []string{}
	for _, name := range keys {
		if !s.includes(name) {
			continue
		}
		selected = append(selected, name)
		out["context"] = project(selected)
		update()
		if size(out) > s.budget && len(selected) == 1 && name == "comments" {
			// A comment-only result needs the actual page, not a duplicate
			// summary of the work. Keep every cursor, deferred marker and item.
			if lean := commentPageContext(data, false); lean != nil {
				out["context"] = lean
				if size(out) > s.budget {
					out["context"] = commentPageContext(data, true)
				}
			}
		}
		if size(out) > s.budget {
			selected = selected[:len(selected)-1]
			omitted = append(omitted, map[string]any{"section": name, "reason": "budget", "chars": size(project([]string{name}))})
			out["context"] = project(selected)
		}
	}
	update()
	for len(selected) > 0 && size(out) > s.budget {
		name := selected[len(selected)-1]
		selected = selected[:len(selected)-1]
		omitted = append(omitted, map[string]any{"section": name, "reason": "budget", "chars": size(project([]string{name}))})
		out["context"] = project(selected)
		update()
	}
	if len(selected) == 0 {
		delete(out, "context")
	}
	if size(out) > s.budget {
		delete(out, "url")
		delete(out, "workspace_id")
		delete(out, "team_id")
		delete(out, "component_id")
		for _, row := range omitted {
			delete(row, "chars")
		}
	}
	if size(out) > s.budget {
		out["omitted"] = []map[string]any{{"section": "context", "reason": "budget"}}
	}
	return out
}

// commentPageContext never fabricates a page for a hidden or missing root.
func commentPageContext(data map[string]any, dropDuplicates bool) map[string]any {
	works, _ := data["works"].([]any)
	for _, raw := range works {
		work, _ := raw.(map[string]any)
		page, _ := work["comments"].(map[string]any)
		if work["id"] != data["rootId"] || page == nil {
			continue
		}
		if dropDuplicates {
			page = maps.Clone(page)
			for key, outer := range map[string]string{"resourceId": "rootId", "workspaceId": "workspaceId", "teamId": "teamId"} {
				if id, ok := page[key].(string); ok && id == data[outer] {
					delete(page, key)
				}
			}
		}
		root := map[string]any{"id": work["id"], "comments": page}
		return map[string]any{"status": data["status"], "rootId": data["rootId"], "works": []any{root}}
	}
	return nil
}
