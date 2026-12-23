package main

import (
	"encoding/json"
	"strconv"
	"strings"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/userapi"
)

// Only link a response when its trusted profile, workspace and route are known.
// Never carry the query string or fragment of a pasted URL into JSON output.
func appBase(a contextcli.Args) string {
	switch {
	case a.Profile == "staging" && a.APIOrigin == "https://monolith.api.riido.io":
		return "https://staging.v2.app.riido.io/"
	case a.Profile == "production" && a.APIOrigin == "https://monolith.riido.io":
		return "https://app.riido.io/"
	default:
		return ""
	}
}

func componentLink(a contextcli.Args, workspace, kind, id, key string) string {
	host := appBase(a)
	if host == "" {
		return ""
	}
	var route string
	switch kind {
	case "task", "subtask":
		sep := strings.LastIndexByte(key, '-')
		if sep <= 0 {
			return ""
		}
		if _, err := strconv.ParseUint(key[sep+1:], 10, 64); err != nil {
			return ""
		}
		route = "teams/" + key[:sep] + "/tasks/"
	case "project", "milestone":
		route = kind + "s/"
	default:
		return ""
	}
	link := host + workspace + "/" + route + id
	checked, err := contextcli.ParseWorkURL(link)
	if err != nil || checked == nil || checked.ID != id || checked.Workspace != workspace {
		return ""
	}
	return link
}

func (s *readSelection) attachLink(a contextcli.Args, out map[string]any, workspace, kind, id, key string) {
	if link := componentLink(a, workspace, kind, id, key); link != "" {
		out["url"] = link
		s.url = link
	}
}

func (s *readSelection) attachRoot(a contextcli.Args, out map[string]any, workspace, id string, details json.RawMessage) {
	var d struct{ ComponentType, KeyNumber string }
	if json.Unmarshal(details, &d) == nil {
		s.attachLink(a, out, workspace, d.ComponentType, id, d.KeyNumber)
	}
}

func attachSavedLink(a contextcli.Args, out map[string]any) {
	kind, _ := out["componentType"].(string)
	id, _ := out["componentId"].(string)
	key, _ := out["keyNumber"].(string)
	if link := componentLink(a, a.Workspace, kind, id, key); link != "" {
		out["url"] = link
		rows, _ := out["results"].([]map[string]any)
		for _, row := range rows {
			if row["label_id"] != nil && row["action"] == "add" && row["success"] == true {
				row["url"] = link
			}
		}
	}
}

func linkedBacklog(a contextcli.Args, q userapi.InspectRequest, raw json.RawMessage) (json.RawMessage, error) {
	var response struct {
		Canonical string                     `json:"canonicalId"`
		TeamKey   string                     `json:"teamKey"`
		Backlog   map[string]json.RawMessage `json:"backlog"`
	}
	var id string
	if json.Unmarshal(raw, &response) != nil || json.Unmarshal(response.Backlog["id"], &id) != nil || id == "" || response.Canonical != "" && response.Canonical != id {
		return nil, userapi.ErrInvalidResponse
	}
	delete(response.Backlog, "url")
	host, path := appBase(a), contextcli.BacklogPath(q.WorkspaceID, response.TeamKey, id)
	if host != "" && path != "" {
		link, err := json.Marshal(host + path)
		if err != nil {
			return nil, err
		}
		response.Backlog["url"] = link
	}
	return json.Marshal(map[string]any{"backlog": response.Backlog})
}
