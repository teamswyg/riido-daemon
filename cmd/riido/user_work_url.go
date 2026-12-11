package main

import (
	"github.com/teamswyg/riido-daemon/internal/cliconfig"
	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/userapi"
)

func bindWorkURL(args *contextcli.Args, raw string, workspaceKinds bool) *contextcli.CLIError {
	link, err := contextcli.ParseWorkURL(raw)
	if err != nil || link == nil {
		return err
	}
	if args.Profile != link.Profile || args.APIOrigin != cliconfig.DefaultAPIOrigin(link.Profile) {
		return contextcli.Fail(contextcli.CodeUsage, "URL과 CLI 프로필이 다른 환경입니다", "--profile "+link.Profile+" 옵션을 사용하세요")
	}
	if args.HasValue("--workspace") && args.Workspace != link.Workspace {
		return contextcli.Fail(contextcli.CodeUsage, "URL과 --workspace가 서로 다릅니다", "URL의 워크스페이스를 확인하세요")
	}
	if args.HasValue("--kind") && args.Value("--kind") != "component" || args.HasValue("--locator-version") && args.Value("--locator-version") != "2" {
		return contextcli.Fail(contextcli.CodeUsage, "작업 URL은 component의 v2 조회를 사용합니다", "--kind와 --locator-version 옵션을 확인하세요")
	}
	if link.Kind != "task" && (!workspaceKinds || args.HasValue("--team-id")) {
		return contextcli.Fail(contextcli.CodeUsage, "이 조회 범위에는 팀 소유 작업의 URL이 필요합니다", "프로젝트·목표는 팀 옵션 없이 work get <URL>로 조회하세요")
	}
	args.WorkURL = link
	if err := args.ApplyDefault("--workspace", link.Workspace); err != nil {
		return err
	}
	return args.ApplyDefault("--locator-version", "2")
}

func workChangeReference(args contextcli.Args, raw string) (userapi.WorkReferenceRequest, *contextcli.CLIError) {
	var request userapi.WorkReferenceRequest
	if err := bindWorkURL(&args, raw, false); err != nil {
		return request, err
	}
	if args.WorkURL != nil {
		request.Reference, request.WorkURL = args.WorkURL.ID, args.WorkURL
		return request, nil
	}
	ref, err := contextcli.ParseWorkspaceWorkRef(raw)
	request.Reference = ref.Value
	return request, err
}
