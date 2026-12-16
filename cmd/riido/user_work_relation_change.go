package main

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/userapi"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

const workRelationChangeUsage = "riido work relations <add|remove> <SOURCE> <TARGET> --type <related-to|blocking|blocked-by|has-duplicate|duplicated-of> --workspace <ID> --team-id <SOURCE-TEAM> [--target-team-id <ID>] [--idempotency-key <KEY>] [--dry-run]"

var relationTypes = map[string]userapi.RelationCategory{
	"related-to": userapi.RelationRelatedTo, "blocking": userapi.RelationBlocking, "blocked-by": userapi.RelationBlockedBy,
	"has-duplicate": userapi.RelationHasDuplicate, "duplicated-of": userapi.RelationDuplicatedOf,
}

func (c contextIO) runWorkRelationChange(action string, raw []string) error {
	id := contextcli.NewRequestID()
	values := []string{"--team-id", "--target-team-id", "--type", "--idempotency-key"}
	args, cliErr := c.parseArgs(raw, contextcli.ArgSpec{UseWorkspace: true, MaxPositionals: 2, Values: values, UniqueValues: values, Bools: []string{"--dry-run"}})
	if cliErr != nil {
		return c.fail(wantsJSON(raw), id, cliErr)
	}
	if args.Help {
		fmt.Fprintln(c.stderr, workRelationChangeUsage)
		return nil
	}
	fail := func(message string) error {
		return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodeUsage, message, workRelationChangeUsage))
	}
	team, targetTeam := args.Value("--team-id"), args.Value("--target-team-id")
	if !args.HasValue("--target-team-id") {
		targetTeam = team
	}
	category, ok := relationTypes[args.Value("--type")]
	if !ok || len(args.Positionals) != 2 || !workChangeID.MatchString(team) || !workChangeID.MatchString(targetTeam) || !workChangeID.MatchString(args.Workspace) {
		return fail("두 작업과 관계 유형, 워크스페이스와 팀을 지정하세요")
	}
	source, cliErr := workChangeReference(args, args.Positionals[0])
	if cliErr != nil {
		return c.fail(args.JSON, id, cliErr)
	}
	target, cliErr := workChangeReference(args, args.Positionals[1])
	if cliErr != nil {
		return c.fail(args.JSON, id, cliErr)
	}
	if source.Reference == target.Reference && team == targetTeam {
		return fail("서로 다른 두 작업을 지정하세요")
	}
	key := id
	if args.HasValue("--idempotency-key") {
		key = args.Value("--idempotency-key")
		if !workRequestKey.MatchString(key) {
			return fail("중복 방지 키의 형식을 확인하세요")
		}
	}
	if args.Bool("--dry-run") {
		plan := map[string]any{"action": action, "source": source.Reference, "target": target.Reference, "type": args.Value("--type"), "workspaceId": args.Workspace, "teamId": team, "targetTeamId": targetTeam, "dryRun": true}
		note := ""
		if action == "add" && (category == userapi.RelationHasDuplicate || category == userapi.RelationDuplicatedOf) {
			duplicate := target.Reference
			if category == userapi.RelationDuplicatedOf {
				duplicate = source.Reference
			}
			plan["duplicate"] = duplicate
			note = " · 중복 작업 " + duplicate + "은 현재 단계에 따라 취소·보관·거절될 수 있습니다"
		}
		return c.succeed(args.JSON, contextcli.NewEnvelope(id, plan), func(w io.Writer, _ any) {
			fmt.Fprintf(w, "%s · %s → %s · %s · 워크스페이스 %s · 팀 %s → %s%s\n", action, source.Reference, target.Reference, args.Value("--type"), args.Workspace, team, targetTeam, note)
		})
	}
	service, err := c.openUserSession(args)
	if err != nil {
		return c.fail(args.JSON, id, userAuthErrorFor(args, err))
	}
	timeout := args.Timeout
	if !args.HasValue("--timeout") {
		timeout = 5 * time.Minute
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	q := userauth.WorkRelationChange{Action: strings.ToUpper(action), Category: string(category), WorkspaceID: args.Workspace, TeamID: team, TargetTeamID: targetTeam, Key: key}
	saved, err := service.ChangeWorkRelation(ctx, q, source, target)
	return c.finishWorkChange(id, args, workRelationChangeUsage, args.Workspace, team, key, saved, err)
}
