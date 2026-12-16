package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"slices"

	"github.com/teamswyg/riido-daemon/internal/cliconfig"
	"github.com/teamswyg/riido-daemon/internal/cliui"
	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/userapi"
)

const repositoryConfigUsage = "riido config link --workspace <ID> --team-id <ID> [--project-id <ID>]\n  riido config target [--verify]\n  riido config unlink"

func currentRepositoryRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	return cliconfig.RepositoryRoot(dir)
}

func repositoryTarget(store cliconfig.Store, r cliconfig.Resolved) (cliconfig.Profile, error) {
	if r.APIOrigin == "" {
		return cliconfig.Profile{}, nil
	}
	root, err := currentRepositoryRoot()
	if err != nil || root == "" {
		return cliconfig.Profile{}, err
	}
	return store.Repository(root, r)
}

func applyRepositoryDefaults(r *cliconfig.Resolved, link cliconfig.Profile, args contextcli.Args) {
	if link.Workspace == "" {
		return
	}
	workspace := args.Value("--workspace")
	if !args.HasValue("--workspace") && r.Sources["workspace"] == "environment" {
		workspace = r.Workspace
	}
	if workspace != "" && workspace != link.Workspace {
		// An explicit workspace must never inherit a team from a different one.
		if r.Sources["team"] != "environment" {
			r.Team, r.Sources["team"] = "", "default"
		}
		return
	}
	if r.Sources["workspace"] != "environment" {
		r.Workspace, r.Sources["workspace"] = link.Workspace, "repository"
	}
	if r.Sources["team"] != "environment" {
		r.Team, r.Sources["team"] = link.Team, "repository"
	}
}

func (c contextIO) runRepositoryConfig(action string, raw []string) error {
	id := contextcli.NewRequestID()
	spec := contextcli.ArgSpec{}
	if action == "target" {
		spec.Bools = []string{"--verify"}
	}
	if action == "link" {
		spec.Values = []string{"--team-id", "--project-id"}
		spec.UniqueValues = []string{"--workspace", "--team-id", "--project-id"}
	}
	args, settings, cliErr := c.parseSettingsWithTeamDefault(raw, spec, false)
	if cliErr != nil {
		return c.fail(wantsJSON(raw), id, cliErr)
	}
	if args.Help {
		fmt.Fprintln(c.stderr, repositoryConfigUsage)
		return nil
	}
	fail := func(message string) error {
		return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodeUsage, message, repositoryConfigUsage))
	}
	if c.environment().Mode == contextcli.ModeAgent {
		return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodeUnsupported, "저장소 설정은 개인 CLI에서 사용할 수 있습니다", repositoryConfigUsage))
	}
	root, err := currentRepositoryRoot()
	if err != nil || root == "" {
		return fail("Git 작업 폴더에서 실행하세요")
	}
	r := settings.resolved
	ctx, cancel := context.WithTimeout(context.Background(), args.Timeout)
	defer cancel()
	if action == "link" {
		workspace, team, project := args.Value("--workspace"), args.Value("--team-id"), args.Value("--project-id")
		if !cliconfig.ValidID(workspace) || !cliconfig.ValidID(team) || args.HasValue("--project-id") && !cliconfig.ValidID(project) {
			return fail("연결할 워크스페이스와 팀 ID를 직접 지정하세요")
		}
		if err := c.verifyRepositoryTarget(ctx, args, workspace, team, project); err != nil {
			return c.fail(args.JSON, id, userAuthErrorFor(args, err))
		}
		if err = settings.store.SetRepository(ctx, root, r, workspace, team, project); err != nil {
			return c.fail(args.JSON, id, settingsError(err))
		}
	} else {
		if args.HasValue("--workspace") || args.HasValue("--cursor") {
			return fail("저장소 연결 조회와 해제는 현재 폴더를 사용합니다")
		}
		if action == "unlink" {
			if err = settings.store.SetRepository(ctx, root, r, "", "", ""); err != nil {
				return c.fail(args.JSON, id, settingsError(err))
			}
		}
	}
	link, err := settings.store.Repository(root, r)
	if err != nil {
		return c.fail(args.JSON, id, settingsError(err))
	}
	if args.Bool("--verify") {
		if link.Workspace == "" {
			return fail("확인할 저장소 연결이 없습니다")
		}
		if err := c.verifyRepositoryTarget(ctx, args, link.Workspace, link.Team, link.Project); err != nil {
			return c.fail(args.JSON, id, userAuthErrorFor(args, err))
		}
	}
	data := map[string]any{"linked": link.Workspace != "", "profile": r.Profile, "workspace": link.Workspace, "team": link.Team, "project": link.Project}
	return c.succeed(args.JSON, contextcli.NewEnvelope(id, data), func(w io.Writer, _ any) {
		if link.Workspace == "" {
			fmt.Fprintln(w, "이 저장소에 연결된 팀이 없습니다.")
			return
		}
		fmt.Fprintf(w, "워크스페이스 %s · 팀 %s", cliui.Safe(link.Workspace), cliui.Safe(link.Team))
		if link.Project != "" {
			fmt.Fprintf(w, " · 프로젝트 %s", cliui.Safe(link.Project))
		}
		fmt.Fprintln(w)
	})
}

func (c contextIO) verifyRepositoryTarget(ctx context.Context, args contextcli.Args, workspace, team, project string) error {
	service, err := c.openUserSession(args)
	if err != nil {
		return err
	}
	if _, err = service.TeamWorkList(ctx, userapi.TeamWorkListRequest{WorkspaceID: workspace, TeamID: team, Limit: 1}); err != nil {
		return err
	}
	if project == "" {
		return nil
	}
	item, err := service.WorkV2(ctx, userapi.WorkReferenceRequest{Reference: project, WorkspaceID: workspace, LocatorVersion: 2})
	if err != nil {
		return err
	}
	if item.ID != project || item.WorkspaceID != workspace || item.ComponentType != "project" || len(item.TeamIDs) > 0 && !slices.Contains(item.TeamIDs, team) {
		return userapi.ErrInvalidRequest
	}
	return nil
}
