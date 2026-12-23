package userapi

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strings"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
)

const workReferenceQuery = `query RiidoCLIWorkReference($reference:String!,$workspaceId:String,$teamId:String){resolveCLIWorkReference(reference:$reference,workspaceId:$workspaceId,teamId:$teamId){schemaVersion workspaceId teamId id key keyNumber componentType}}`

const (
	workReferenceV2Fields        = `query RiidoCLIWorkReference($reference:String!,$workspaceId:String,$teamId:String){resolveCLIWorkReference(reference:$reference,workspaceId:$workspaceId,teamId:$teamId,locatorVersion:2){schemaVersion workspaceId teamId id key keyNumber componentType`
	workReferenceV2Query         = workReferenceV2Fields + "}}"
	templateReferenceV2Query     = workReferenceV2Fields + " isTemplate}}"
	templateEditReferenceV2Query = workReferenceV2Fields + " updatedAt isTemplate}}"
)

var ErrAmbiguousWorkReference = errors.New("multiple readable works match this key; specify the work ID and team")

var resolvedWorkIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{8,64}$`)

type WorkReferenceRequest struct {
	IncludeTaskTemplate bool                `json:"-"`
	Reference           string              `json:"reference"`
	WorkspaceID         string              `json:"workspaceId,omitempty"`
	TeamID              string              `json:"teamId,omitempty"`
	IncludeVersion      bool                `json:"-"`
	LocatorVersion      int                 `json:"-"`
	WorkURL             *contextcli.WorkURL `json:"-"`
}

func (q WorkReferenceRequest) Valid() bool {
	if u := q.WorkURL; u != nil && (q.LocatorVersion != 2 || q.Reference != u.ID || q.WorkspaceID != u.Workspace) {
		return false
	}
	ref, err := q.parsed()
	if !validLocatorVersion(q.LocatorVersion) || (q.LocatorVersion == 2 && q.WorkspaceID == "") {
		return false
	}
	return err == nil && (ref.Kind == contextcli.WorkRefKey || q.LocatorVersion == 2 && resolvedWorkIDPattern.MatchString(q.Reference)) && ref.Value == q.Reference && len(q.Reference) <= 128 &&
		(q.WorkspaceID != "" || q.TeamID != "") &&
		(q.WorkspaceID == "" || workspaceIDPattern.MatchString(q.WorkspaceID)) &&
		(q.TeamID == "" || resolvedWorkIDPattern.MatchString(q.TeamID))
}

func (q WorkReferenceRequest) parsed() (contextcli.WorkRef, *contextcli.CLIError) {
	if q.WorkURL != nil && resolvedWorkIDPattern.MatchString(q.Reference) {
		return contextcli.WorkRef{Kind: contextcli.WorkRefID, Value: q.Reference}, nil
	}
	if q.LocatorVersion == 2 {
		return contextcli.ParseWorkspaceWorkRef(q.Reference)
	}
	return contextcli.ParseWorkRef(q.Reference)
}

type ResolvedWorkReference struct {
	IsTemplate    bool    `json:"isTemplate,omitempty"`
	SchemaVersion string  `json:"schemaVersion"`
	WorkspaceID   string  `json:"workspaceId"`
	TeamID        *string `json:"teamId"`
	ID            string  `json:"id"`
	Key           string  `json:"key"`
	KeyNumber     string  `json:"keyNumber"`
	ComponentType string  `json:"componentType"`
	UpdatedAt     string  `json:"updatedAt,omitempty"`
}

func (r Reader) ResolveWorkReference(ctx context.Context, q WorkReferenceRequest) (ResolvedWorkReference, error) {
	if !q.Valid() {
		return ResolvedWorkReference{}, ErrInvalidRequest
	}
	var data struct {
		Work json.RawMessage `json:"resolveCLIWorkReference"`
	}
	query := workReferenceQuery
	if q.LocatorVersion == 2 {
		switch {
		case q.IncludeTaskTemplate && q.IncludeVersion:
			query = templateEditReferenceV2Query
		case q.IncludeTaskTemplate:
			query = templateReferenceV2Query
		case q.IncludeVersion:
			query = workReferenceV2Fields + " updatedAt}}"
		default:
			query = workReferenceV2Query
		}
	}
	if err := r.read(ctx, query, q, &data); err != nil {
		if errors.Is(err, ErrConflict) {
			return ResolvedWorkReference{}, ErrAmbiguousWorkReference
		}
		return ResolvedWorkReference{}, err
	}
	var w ResolvedWorkReference
	if json.Unmarshal(data.Work, &w) != nil || !nullableFieldPresent(data.Work, "teamId") || w.SchemaVersion != locatorSchema("riido-work-reference", q.LocatorVersion) || !workspaceIDPattern.MatchString(w.WorkspaceID) ||
		!validLocatorTeam(q.LocatorVersion, "component", w.ComponentType, w.TeamID) || !resolvedWorkIDPattern.MatchString(w.ID) ||
		(w.TeamID != nil && !resolvedWorkIDPattern.MatchString(*w.TeamID)) ||
		w.ComponentType == "" ||
		(q.WorkspaceID != "" && w.WorkspaceID != q.WorkspaceID) || (q.TeamID != "" && w.TeamID != nil && *w.TeamID != q.TeamID) {
		return ResolvedWorkReference{}, ErrInvalidResponse
	}
	if u := q.WorkURL; u != nil {
		matchingKind := w.ComponentType == u.Kind || (u.Kind == "task" && w.ComponentType == "subtask")
		if w.ID != u.ID || !matchingKind {
			return ResolvedWorkReference{}, ErrNotFound
		}
	}
	ref, _ := q.parsed()
	if w.IsTemplate {
		centralTemplate := (w.ComponentType == "project" || w.ComponentType == "milestone") && q.TeamID == "" && w.TeamID == nil && !q.IncludeVersion
		if !q.IncludeTaskTemplate || q.LocatorVersion != 2 || ref.Kind != contextcli.WorkRefID || w.ID != q.Reference || !centralTemplate && w.ComponentType != "task" && w.ComponentType != "subtask" || !validReferenceKeyFields(data.Work, true) {
			return ResolvedWorkReference{}, ErrInvalidResponse
		}
		return w, nil
	}
	central := w.ComponentType == "project" || w.ComponentType == "milestone"
	// A legacy alias still resolves an ID after workspace keys are retired.
	// Only an explicitly null pair represents that response on the v1 wire.
	if central && q.LocatorVersion != 2 && ref.Kind == contextcli.WorkRefKey && w.Key == "" && w.KeyNumber == "" {
		if !validReferenceKeyFields(data.Work, true) {
			return ResolvedWorkReference{}, ErrInvalidResponse
		}
		return w, nil
	}
	if central && q.LocatorVersion == 2 {
		// Keyless workspace resources are still required to carry both selected
		// fields. Current GraphQL returns null pairs; older readers may return
		// empty string pairs. Missing or mixed fields are invalid.
		if !validReferenceKeyFields(data.Work, false) || (w.Key == "") != (w.KeyNumber == "") || ref.Kind == contextcli.WorkRefID && w.ID != q.Reference {
			return ResolvedWorkReference{}, ErrInvalidResponse
		}
		if w.Key == "" {
			return w, nil
		}
	}
	if w.KeyNumber == "" {
		return ResolvedWorkReference{}, ErrInvalidResponse
	}
	if q.LocatorVersion == 2 {
		// Native aliases resolve to the current canonical key. Compare the
		// returned pair internally, never against a historical request key.
		if w.Key == "" || ref.Kind == contextcli.WorkRefID && w.ID != q.Reference {
			return ResolvedWorkReference{}, ErrInvalidResponse
		}
		if !strings.EqualFold(w.KeyNumber, w.Key) {
			parts := strings.SplitN(strings.ToUpper(w.Key), "-", 2)
			if len(parts) != 2 || w.KeyNumber != parts[1] {
				return ResolvedWorkReference{}, ErrInvalidResponse
			}
		}
		return w, nil
	}
	if ref.Kind != contextcli.WorkRefKey {
		if w.ID != q.Reference {
			return ResolvedWorkReference{}, ErrInvalidResponse
		}
		return w, nil
	}
	if strings.ToUpper(w.Key) != q.Reference {
		return ResolvedWorkReference{}, ErrInvalidResponse
	}
	// keyNumber may contain either the full key or just its number.
	if strings.ToUpper(w.KeyNumber) != q.Reference && w.KeyNumber != strings.SplitN(q.Reference, "-", 2)[1] {
		return ResolvedWorkReference{}, ErrInvalidResponse
	}
	return w, nil
}

func validReferenceKeyFields(raw json.RawMessage, requireNull bool) bool {
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil {
		return false
	}
	key, keyOK := fields["key"]
	number, numberOK := fields["keyNumber"]
	if !keyOK || !numberOK {
		return false
	}
	keyNull, numberNull := strings.TrimSpace(string(key)) == "null", strings.TrimSpace(string(number)) == "null"
	if requireNull || keyNull || numberNull {
		return keyNull && numberNull
	}
	var k, n string
	return json.Unmarshal(key, &k) == nil && json.Unmarshal(number, &n) == nil
}
