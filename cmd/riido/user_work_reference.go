package main

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/teamswyg/riido-daemon/internal/standalonecli"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/userapi"
)

// Capture settings once. Workspace defaults apply only to component keys,
// preserving existing ID commands and their explicit workspace rejection.
func (c contextIO) parseUserWorkArgs(raw []string, spec contextcli.ArgSpec, component bool) (contextcli.Args, *contextcli.CLIError) {
	spec.UseWorkspace = false
	args, settings, err := c.parseSettingsWithTeamDefault(raw, spec, false)
	if err != nil {
		return args, err
	}
	version, versionErr := userLocatorVersion(args)
	if versionErr != nil {
		return args, versionErr
	}
	if settings == nil {
		return args, err
	}
	value := args.Value("--work")
	if len(args.Positionals) > 0 {
		value = args.Positionals[0]
	}
	if component {
		if err := bindWorkURL(&args, value, slices.Contains(spec.Values, "--locator-version")); err != nil || args.WorkURL != nil {
			return args, err
		}
	}
	if slices.Contains(spec.Values, "--team-id") {
		if err := args.ApplyDefault("--team-id", settings.resolved.Team); err != nil {
			return args, err
		}
	}
	if !component || (version != 2 && args.HasValue("--kind") && args.Value("--kind") != "component") {
		return args, nil
	}
	ref, parseErr := contextcli.ParseWorkRef(value)
	if version == 2 || parseErr == nil && ref.Kind == contextcli.WorkRefKey {
		if err = args.ApplyDefault("--workspace", settings.resolved.Workspace); err != nil {
			return args, err
		}
	}
	return args, nil
}

// A workspace is sufficient for native IDs, including teamless projects.
func relatedWorkTarget(args contextcli.Args, raw string) (string, string, *contextcli.CLIError) {
	if args.Workspace != "" && !args.HasValue("--locator-version") {
		if err := args.ApplyDefault("--locator-version", "2"); err != nil {
			return "", "", err
		}
	}
	return userWorkTarget(args, raw)
}

func workDetailTarget(args contextcli.Args, raw string) (string, string, *contextcli.CLIError) {
	if ref, err := contextcli.ParseWorkRef(raw); err == nil && ref.Kind == contextcli.WorkRefID && args.Workspace != "" && args.WorkURL == nil {
		return relatedWorkTarget(args, raw)
	}
	return userWorkTarget(args, raw)
}

func userWorkTarget(args contextcli.Args, raw string) (string, string, *contextcli.CLIError) {
	return scopedWorkTarget(args, raw, false)
}

func scopedWorkTarget(args contextcli.Args, raw string, allowIDWorkspace bool) (string, string, *contextcli.CLIError) {
	version, versionErr := userLocatorVersion(args)
	if versionErr != nil {
		return "", "", versionErr
	}
	var ref contextcli.WorkRef
	var err *contextcli.CLIError
	switch {
	case args.WorkURL != nil:
		ref = contextcli.WorkRef{Kind: contextcli.WorkRefID, Value: args.WorkURL.ID}
	case version == 2:
		ref, err = contextcli.ParseWorkspaceWorkRef(raw)
	default:
		ref, err = contextcli.ParseWorkRef(raw)
	}
	if err != nil {
		return "", "", err
	}
	team := strings.TrimSpace(args.Value("--team-id"))
	if team != "" {
		team, err = userRelationID(team)
		if err != nil {
			return "", "", err
		}
	} else if args.HasValue("--team-id") {
		return "", "", contextcli.Fail(contextcli.CodeUsage, "팀 ID가 비어 있습니다", "--team-id에 실제 팀 ID를 지정하세요")
	}
	switch {
	case version == 2:
		if !(userapi.WorkReferenceRequest{Reference: ref.Value, WorkspaceID: args.Workspace, TeamID: team, LocatorVersion: 2, WorkURL: args.WorkURL}).Valid() {
			return "", "", contextcli.Fail(contextcli.CodeUsage, "버전 2 작업 조회에는 워크스페이스와 작업 키 또는 ID가 필요합니다", "--locator-version 2 --workspace <WORKSPACE-ID>를 지정하세요")
		}
	case ref.Kind == contextcli.WorkRefKey:
		if !(userapi.WorkReferenceRequest{Reference: ref.Value, WorkspaceID: args.Workspace, TeamID: team}).Valid() || (args.HasValue("--workspace") && args.Workspace == "") || (team == "" && args.Workspace == "") {
			return "", "", contextcli.Fail(contextcli.CodeUsage, "표시 키에는 워크스페이스 또는 팀이 필요합니다", "--workspace <WORKSPACE-ID> 또는 --team-id <TEAM-ID>를 지정하세요 (riido workspace use <WORKSPACE-ID>로 기본값을 저장할 수 있어요)")
		}
	default:
		if team == "" {
			return "", "", contextcli.Fail(contextcli.CodeUsage, "작업 ID와 --team-id가 필요합니다", "작업의 실제 팀 ID를 지정하세요")
		}
		if args.HasValue("--workspace") && allowIDWorkspace {
			if !workChangeID.MatchString(args.Workspace) {
				return "", "", contextcli.Fail(contextcli.CodeUsage, "워크스페이스 ID를 확인하세요", "--workspace <WORKSPACE-ID>")
			}
		} else if args.HasValue("--workspace") {
			return "", "", contextcli.Fail(contextcli.CodeUnsupported, "ID 조회에는 --workspace를 지정할 수 없습니다", "작업 ID와 실제 팀 ID만 지정하세요")
		}
	}
	return ref.Value, team, nil
}

func userLocatorVersion(args contextcli.Args) (int, *contextcli.CLIError) {
	if !args.HasValue("--locator-version") || args.Value("--locator-version") == "1" {
		return 1, nil
	}
	if args.Value("--locator-version") == "2" {
		return 2, nil
	}
	return 0, contextcli.Fail(contextcli.CodeUsage, "locator-version은 1 또는 2여야 합니다", "기존 API는 1, 워크스페이스 작업 조회는 2를 사용하세요")
}

func userV2Reference(args contextcli.Args, id, team string) userapi.WorkReferenceRequest {
	return userapi.WorkReferenceRequest{Reference: id, WorkspaceID: args.Workspace, TeamID: team, LocatorVersion: 2}
}

func userWorkBodyHint(work, team, workspace, version string) string {
	hint := fmt.Sprintf("riido work body %q", work)
	if team != "" {
		hint += fmt.Sprintf(" --team-id %q", team)
	}
	if workspace != "" {
		hint += fmt.Sprintf(" --workspace %q", workspace)
	}
	return hint + fmt.Sprintf(" --part metadata --version %q --offset 0 --limit 65536 --json", version)
}

func workReadError(args contextcli.Args, err error) *contextcli.CLIError {
	e := userAuthErrorFor(args, err)
	if e.Code == contextcli.CodePermissionDenied && !args.HasValue("--locator-version") && args.WorkURL == nil {
		e.NextAction += ". 워크스페이스 소속의 프로젝트·목표라면 --workspace와 --locator-version 2로 조회하세요."
	}
	return e
}

// Related reads use the native workspace locator before reading any scope.
// Legacy IDs supplied with a team only must first resolve that team's workspace.
// A denial is final. Never retry an access failure under a different scope.
func relatedReadVersion(ctx context.Context, session *standalonecli.Service, args *contextcli.Args, work, team string) (int, error) {
	if args.HasValue("--locator-version") || args.WorkURL != nil {
		v, _ := userLocatorVersion(*args)
		return v, nil
	}
	if args.Workspace == "" {
		detail, err := session.Work(ctx, work, team)
		if err != nil {
			return 0, err
		}
		if detail.WorkspaceID == "" {
			return 0, userapi.ErrInvalidResponse
		}
		args.Workspace = detail.WorkspaceID
	}
	return 2, nil
}
