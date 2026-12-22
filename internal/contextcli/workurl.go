package contextcli

import (
	"net/url"
	"regexp"
	"strings"
)

// WorkURL carries only the selectors needed to read a copied work link.
// The route's team key is a web navigation label, not an API team ID.
type WorkURL struct {
	Profile   string
	Workspace string
	ID        string
	Kind      string
}

var routeTeamKey = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_-]{0,63}$`)

// ParseWorkURL returns nil for ordinary ID/key arguments, or an error for an
// unsupported web link. It never includes pasted query text in errors.
func ParseWorkURL(raw string) (*WorkURL, *CLIError) {
	if !strings.Contains(raw, "://") {
		return nil, nil
	}
	bad := func() (*WorkURL, *CLIError) {
		return nil, Fail(CodeUsage, "지원하는 Riido 작업 URL이 아닙니다", "웹에서 작업, 프로젝트 또는 목표 상세 주소를 복사하세요")
	}
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "https" || u.User != nil || strings.Contains(u.EscapedPath(), "%") {
		return bad()
	}
	var link WorkURL
	switch strings.ToLower(u.Host) {
	case "app.riido.io":
		link.Profile = "production"
	case "staging.v2.app.riido.io":
		link.Profile = "staging"
	default:
		return bad()
	}
	parts := strings.Split(strings.TrimSuffix(strings.TrimPrefix(u.Path, "/"), "/"), "/")
	switch {
	case len(parts) == 3 && parts[1] == "projects":
		link.Kind = "project"
	case len(parts) == 3 && parts[1] == "milestones":
		link.Kind = "milestone"
	case len(parts) == 5 && parts[1] == "teams" && routeTeamKey.MatchString(parts[2]) && parts[3] == "tasks":
		link.Kind = "task"
	default:
		return bad()
	}
	link.Workspace, link.ID = parts[0], parts[len(parts)-1]
	if !workIDPattern.MatchString(link.Workspace) || !workIDPattern.MatchString(link.ID) {
		return bad()
	}
	return &link, nil
}

// BacklogPath validates each trusted response identifier separately. Backlog
// links are output only and do not extend the work get input grammar.
func BacklogPath(workspace, teamKey, id string) string {
	if !workIDPattern.MatchString(workspace) || !routeTeamKey.MatchString(teamKey) || !workIDPattern.MatchString(id) {
		return ""
	}
	return workspace + "/teams/" + teamKey + "/backlogs/" + id
}
