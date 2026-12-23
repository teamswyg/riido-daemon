package main

import (
	"encoding/json"

	"github.com/teamswyg/riido-daemon/internal/userapi"
)

// Only enrich an explicitly selected root. Never copy document contents from
// the secondary read or replace the context's own versioned body pages.
func contextDetailV2(details *json.RawMessage, workspace, id string, omit bool, read func() (userapi.WorkV2, error)) error {
	if len(*details) == 0 || string(*details) == "null" {
		return nil
	}
	var target struct {
		ID, UpdatedAt string
		Document      *struct{ ID string }
	}
	if json.Unmarshal(*details, &target) != nil || target.ID != id || target.UpdatedAt == "" {
		return userapi.ErrInvalidResponse
	}
	v, err := read()
	if err != nil {
		return err
	}
	if v.WorkspaceID != workspace || v.ID != id || v.UpdatedAt != target.UpdatedAt || v.SchemaVersion == "" {
		return userapi.ErrInvalidResponse
	}
	raw := *details
	if err = contextParents(&raw, id, func() (userapi.Work, error) { return v.Work, nil }); err != nil {
		return err
	}
	var obj map[string]json.RawMessage
	if err = json.Unmarshal(raw, &obj); err != nil {
		return err
	}
	for key, value := range map[string]any{"schemaVersion": v.SchemaVersion, "canEdit": v.CanEdit, "importance": v.Importance, "urgent": v.Urgent, "backlog": v.Backlog} {
		if obj[key], err = json.Marshal(value); err != nil {
			return err
		}
	}
	if omit && target.Document != nil {
		if v.Document == nil || target.Document.ID == "" || target.Document.ID != v.Document.ID {
			return userapi.ErrInvalidResponse
		}
		var doc, meta map[string]json.RawMessage
		v.OmitBody()
		b, e := json.Marshal(v.Document)
		if e != nil || json.Unmarshal(b, &meta) != nil || json.Unmarshal(obj["document"], &doc) != nil {
			return userapi.ErrInvalidResponse
		}
		delete(doc, "HTMLContent")
		for _, k := range []string{"HTMLContent_omitted", "HTMLContent_chars", "has_body"} {
			doc[k] = meta[k]
		}
		if obj["document"], err = json.Marshal(doc); err != nil {
			return err
		}
	}
	*details, err = json.Marshal(obj)
	return err
}
