package main

import (
	"encoding/json"
	"strconv"
	"strings"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
)

// Only link a response when its trusted profile, workspace and route are known.
// Never carry the query string or fragment of a pasted URL into JSON output.
func componentLink(a contextcli.Args, workspace, kind, id, key string) string {
	var host string
	switch {
	case a.Profile == "staging" && a.APIOrigin == "https://monolith.api.riido.io":
		host = "https://staging.v2.app.riido.io/"
	case a.Profile == "production" && a.APIOrigin == "https://monolith.riido.io":
		host = "https://app.riido.io/"
	default:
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
	}
}
