package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

const projectDetailLookup = "riido work get <ID> --workspace <WORKSPACE-ID> --locator-version 2 --json"

func projectOptionsLookup(kind string) string {
	return "riido work options " + kind + "s --workspace <WORKSPACE-ID> --with-updated-at"
}

func projectCreateUsage(kind string) string {
	parent := ""
	if kind == "milestone" {
		parent = " --project-id <ID>"
	}
	return "riido " + kind + " create --workspace <ID> --title <TEXT>" + parent + " [--dry-run|--confirm --idempotency-key <KEY>]"
}

func projectEditUsage(kind string) string {
	start := ""
	switch kind {
	case "project":
		start = " [--start-date YYYY-MM-DD|--clear-start-date]"
	case "milestone":
		start = " [--project-id <ID>]"
	}
	return "riido " + kind + " edit <ID> [--add-member ID] [--remove-member ID] [--add-label ID] [--remove-label ID] --workspace <ID> --expected-updated-at <TIME> [--title <TEXT>] [(--description <MARKDOWN>|--description-file <PATH|->) --expected-body-revision <SHA256> [--input-format markdown|html] [--return-content true|false]]" + start + " [--end-date YYYY-MM-DD|--clear-end-date] [--timezone <ZONE>] [--dry-run|--confirm --idempotency-key <KEY>]"
}

func projectArchiveUsage(kind, sub string) string {
	return "riido " + kind + " " + sub + " <ID> --workspace <ID> --expected-updated-at <TIME> [--dry-run|--confirm --idempotency-key <KEY>]"
}

func projectCommandSpec(kind, sub string) (contextcli.ArgSpec, string) {
	spec := contextcli.ArgSpec{UseWorkspace: true, Values: []string{"--idempotency-key"}, Bools: []string{"--dry-run", "--confirm"}}
	var usage string
	if sub != "create" {
		spec.MaxPositionals, spec.AllowHyphenID = 1, true
		spec.Values = append(spec.Values, "--expected-updated-at")
	}
	switch sub {
	case "create":
		usage = projectCreateUsage(kind)
		spec.Values = append(spec.Values, "--title")
		if kind == "milestone" {
			spec.Values = append(spec.Values, "--project-id")
		}
	case "edit":
		usage = projectEditUsage(kind)
		spec.Values = append(spec.Values, "--metadata-description", "--add-member", "--remove-member", "--add-label", "--remove-label")
		if kind == "milestone" {
			spec.Values = append(spec.Values, "--project-id")
		}
		spec.Values = append(spec.Values, "--title", "--end-date", "--timezone", "--input-format", "--return-content", "--description", "--description-file", "--expected-body-revision")
		spec.Bools = append(spec.Bools, "--clear-end-date", "--clear-metadata-description")
		usage += " [--metadata-description TEXT | --clear-metadata-description]"
		if kind == "project" {
			spec.Values = append(spec.Values, "--start-date")
			spec.Bools = append(spec.Bools, "--clear-start-date")
		}
	case "trash", "delete":
		if sub == "trash" && kind == "project" || sub == "delete" && kind == "milestone" {
			spec.Bools = append(spec.Bools, "--ack-milestone-deletion")
			usage = projectRemoveUsage(kind)
		}
	case "archive", "restore":
		usage = projectArchiveUsage(kind, sub)
	}
	if sub == "create" || sub == "edit" {
		spec.Values = append(spec.Values, "--attributes", "--return-component-data")
		usage += " [--attributes JSON] [--return-component-data true|false]"
	}
	for _, v := range spec.Values {
		switch v {
		case "--add-member", "--remove-member", "--add-label", "--remove-label":
			spec.RepeatValues = append(spec.RepeatValues, v)
		default:
			spec.UniqueValues = append(spec.UniqueValues, v)
		}
	}
	return spec, usage
}

func runProjectManagement(c contextIO, kind string, raw []string) error {
	id := contextcli.NewRequestID()
	sub := ""
	if len(raw) > 0 {
		sub = raw[0]
	}
	spec, usage := projectCommandSpec(kind, sub)
	if usage == "" {
		usage = projectCreateUsage(kind) + "\n" + projectEditUsage(kind) + "\n" + projectArchiveUsage(kind, "archive") + "\n" + projectArchiveUsage(kind, "restore") + "\n" + projectRemoveUsage(kind)
		if len(raw) == 1 && (sub == "--help" || sub == "-h") {
			fmt.Fprintln(c.stdout, usage)
			return nil
		}
		return c.fail(wantsJSON(raw), id, contextcli.Fail(contextcli.CodeUsage, "사용할 명령을 확인하세요.", usage))
	}
	args, e := c.parseArgs(raw[1:], spec)
	if e != nil {
		return c.fail(wantsJSON(raw), id, e)
	}
	if args.Help {
		fmt.Fprintln(c.stdout, usage)
		if sub == "edit" {
			fmt.Fprintln(c.stdout, "본문과 수정 버전 확인 · riido document get <ID> --kind component --team-id <같은 워크스페이스의 팀 ID>")
		}
		if sub != "create" {
			fmt.Fprintln(c.stdout, "수정 시각 확인 · "+projectDetailLookup)
			fmt.Fprintln(c.stdout, "data.work.updatedAt의 소수점 아래 여섯 자리까지 --expected-updated-at에 그대로 넣으세요.")
			fmt.Fprintln(c.stdout, "구버전 서버에서는 목록에서 확인하세요 · "+projectOptionsLookup(kind))
		}
		return nil
	}
	if c.environment().Mode == contextcli.ModeAgent {
		return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodeUnsupported, "프로젝트와 목표는 개인 CLI에서 관리할 수 있습니다.", usage))
	}
	q := userauth.ProjectChange{WorkspaceID: args.Workspace, Kind: kind, Action: map[string]string{"create": "CREATE", "edit": "UPDATE", "archive": "ARCHIVE", "restore": "RESTORE", "trash": "TRASH", "delete": "TRASH"}[sub], Key: args.Value("--idempotency-key")}
	if !validComponentReturn(args) {
		return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodeUsage, "--return-component-data는 true 또는 false로 지정하세요", usage))
	}
	q.MetadataDescription, q.ClearMetadataDescription = componentMetadata(args)
	if args.HasValue("--attributes") {
		a, ok := userauth.ParseCLIAttributes(kind+"."+strings.ToLower(q.Action), args.Value("--attributes"))
		if !ok {
			return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodeUsage, "속성 키와 JSON을 확인하세요.", usage))
		}
		q.Attributes = a
	}
	if args.HasValue("--title") {
		title := args.Value("--title")
		q.Title = &title
	}
	for _, delta := range []struct {
		flag, key string
		target    **string
	}{
		{"--add-member", "addMemberIds", &q.AddMember}, {"--remove-member", "removeMemberIds", &q.RemoveMember}, {"--add-label", "addLabelIds", &q.AddLabel}, {"--remove-label", "removeLabelIds", &q.RemoveLabel},
	} {
		values := args.Repeated[delta.flag]
		if len(values) == 0 {
			continue
		}
		if !repeatedDelta(args) {
			*delta.target = &values[0]
			continue
		}
		if q.Attributes == nil {
			q.Attributes = make(map[string]any)
		}
		if _, ok := q.Attributes[delta.key]; ok {
			return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodeUsage, "같은 참여자·태그 옵션을 중복 지정할 수 없습니다.", usage))
		}
		list := make([]any, len(values))
		for j, v := range values {
			list[j] = v
		}
		q.Attributes[delta.key] = list
	}
	if args.HasValue("--project-id") {
		parent := args.Value("--project-id")
		q.ProjectID = &parent
	}
	if sub != "create" {
		if len(args.Positionals) == 1 {
			q.ComponentID = &args.Positionals[0]
		}
		q.ExpectedUpdatedAt = args.Value("--expected-updated-at")
	}
	if sub == "edit" {
		if args.HasValue("--input-format") {
			v := args.Value("--input-format")
			q.InputFormat = &v
		}
		if args.HasValue("--description") && args.HasValue("--description-file") {
			return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodeUsage, "본문 입력 방법을 하나만 선택하세요.", usage))
		}
		if args.HasValue("--description") {
			text := args.Value("--description")
			q.Description = &text
		}
		if args.HasValue("--description-file") {
			text, err := readWorkDescription(args.Value("--description-file"), c.stdin)
			if err != nil {
				return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodeUsage, err.Error(), usage))
			}
			q.Description = &text
		}
		q.ExpectedBodyRevision = args.Value("--expected-body-revision")
		if !validContentReturn(args, q.Description) {
			return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodeUsage, "본문을 편집할 때 --return-content true 또는 false를 지정하세요.", usage))
		}
		var dates userauth.WorkFields
		if err := parseWorkDates(args, &dates); err != nil {
			return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodeUsage, err.Error(), usage))
		}
		q.StartDate, q.EndDate, q.ClearStartDate, q.ClearEndDate = dates.StartDate, dates.EndDate, dates.ClearStartDate, dates.ClearEndDate
	}
	if sub == "create" && kind == "milestone" && q.ProjectID == nil {
		return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodeUsage, "목표를 만들 프로젝트를 --project-id로 지정하세요.", usage))
	}
	confirm := args.Bool("--confirm")
	if q.Action == "TRASH" && confirm && !args.Bool("--ack-milestone-deletion") {
		return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodeUsage, "목표는 영구 삭제됩니다. 영향을 확인한 후 --ack-milestone-deletion을 지정하세요.", usage))
	}
	if !q.Valid() || confirm && (args.Bool("--dry-run") || q.Key == "") {
		return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodeUsage, "워크스페이스, 변경할 내용과 실행 옵션을 확인하세요.", usage))
	}
	if !confirm {
		impact := ""
		if q.Action == "TRASH" {
			impact = "목표가 영구 삭제되며 연결된 작업에서 목표가 해제됩니다."
			if kind == "project" {
				impact = "프로젝트와 하위 작업을 휴지통에 보내고 연결된 목표는 영구 삭제합니다."
			}
		}
		if sub == "archive" {
			impact = "이 항목과 연결된 하위 목표·작업을 함께 보관합니다."
		}
		if sub == "restore" {
			impact = "이 항목과 보관된 상위 항목을 복구합니다. 하위 항목은 각각 복구할 수 있습니다."
		}
		preview := map[string]any{"mode": "user", "completed": false, "change": q}
		if impact != "" {
			preview["impact"] = impact
		}
		return c.succeed(args.JSON, contextcli.NewEnvelope(id, preview), func(w io.Writer, _ any) {
			label := "프로젝트"
			if kind == "milestone" {
				label = "목표"
			}
			action := map[string]string{"create": "생성", "edit": "수정", "archive": "보관", "restore": "복구", "trash": "휴지통 이동", "delete": "영구 삭제"}[sub]
			fmt.Fprintf(w, "%s %s 미리보기\n", label, action)
			if q.ComponentID != nil {
				fmt.Fprintf(w, "대상 %s\n마지막 수정 시각 %s\n", *q.ComponentID, q.ExpectedUpdatedAt)
			}
			if impact != "" {
				fmt.Fprintln(w, impact)
			}
			fmt.Fprintf(w, "워크스페이스 %s\n", q.WorkspaceID)
			if q.Description != nil {
				fmt.Fprintf(w, "바꿀 본문 (%d바이트)\n%s\n", len(*q.Description), *q.Description)
			}
			for name, v := range map[string]*string{"참여자 추가": q.AddMember, "참여자 제외": q.RemoveMember, "태그 추가": q.AddLabel, "태그 제거": q.RemoveLabel} {
				if v != nil {
					fmt.Fprintln(w, name, oneLine(*v))
				}
			}
			if q.Attributes != nil {
				fmt.Fprintf(w, "속성 %q\n", fmt.Sprint(q.Attributes))
			}
			if q.MetadataDescription != nil {
				fmt.Fprintf(w, "설명 속성 %q\n", *q.MetadataDescription)
			}
			if q.ClearMetadataDescription {
				fmt.Fprintln(w, "설명 속성 해제")
			}
			if q.Title != nil {
				fmt.Fprintf(w, "제목 %q\n", *q.Title)
			}
			for _, date := range []struct {
				label, flag string
				clear       bool
			}{{"시작일", "--start-date", q.ClearStartDate}, {"마감일", "--end-date", q.ClearEndDate}} {
				if date.clear {
					fmt.Fprintf(w, "%s 해제\n", date.label)
				} else if args.HasValue(date.flag) {
					fmt.Fprintf(w, "%s %s\n", date.label, args.Value(date.flag))
				}
			}
			if q.ProjectID != nil {
				fmt.Fprintf(w, "상위 프로젝트 %s\n", *q.ProjectID)
			}
			fmt.Fprintln(w, "저장하려면 --confirm --idempotency-key <KEY>를 지정하세요.")
		})
	}
	s, err := c.openUserSession(args)
	if err != nil {
		return c.fail(args.JSON, id, userAuthErrorFor(args, err))
	}
	ctx, cancel := context.WithTimeout(context.Background(), userWriteTimeout(args, true))
	defer cancel()
	var receipt *userauth.DocumentReceipt
	if q.Description != nil {
		ctx, receipt = userauth.WithDocumentReceipt(ctx, args.Value("--return-content") == "true")
	}
	ctx, component := userauth.WithComponentReceipt(ctx, (sub == "create" || sub == "edit") && args.Value("--return-component-data") != "false")
	saved, err := s.ChangeProject(ctx, q)
	if err != nil {
		return c.fail(args.JSON, id, projectChangeError(args, err, usage))
	}
	result := map[string]any{"mode": "user", "completed": true, "kind": kind, "id": saved}
	if q.Action == "ARCHIVE" || q.Action == "RESTORE" {
		result["archived"], result["component_type"], result["component_id"] = q.Action == "ARCHIVE", kind, saved
	}
	receipt.AddTo(result)
	component.AddTo(result)
	attachSavedLink(args, result)
	return c.succeed(args.JSON, contextcli.NewEnvelope(id, result), func(w io.Writer, _ any) { fmt.Fprintf(w, "저장 완료 · %s\n", saved) })
}

func projectChangeError(args contextcli.Args, err error, usage string) *contextcli.CLIError {
	var apiErr *userauth.Error
	if errors.As(err, &apiErr) {
		switch apiErr.Code {
		case "WORK_CHANGE_DENIED":
			return contextcli.Fail(contextcli.CodePermissionDenied, "프로젝트와 목표를 관리하려면 워크스페이스 관리자 권한이 필요합니다.", "로그인 계정과 워크스페이스를 확인하세요. 관리자라면 대상 ID와 접근 권한도 확인하세요.")
		case "WORK_CHANGE_CONFLICT":
			if len(args.Positionals) == 0 {
				return contextcli.Fail(contextcli.CodeConflict, "프로젝트나 목표의 저장 요청이 충돌했습니다.", "기존 요청의 내용과 요청 키를 확인하고 같은 변경이 이미 저장됐는지 검토하세요.")
			}
			return contextcli.Fail(contextcli.CodeConflict, "프로젝트나 목표가 변경됐거나 요청 키가 다른 내용에 사용됐습니다.", projectDetailLookup+" 명령으로 최신 내용과 수정 시각을 조회하세요. 변경 내용과 본문 버전, 요청 키를 확인한 뒤 다시 시도하세요.")
		case "WORK_CHANGE_INVALID":
			return contextcli.Fail(contextcli.CodeUsage, "프로젝트 또는 목표 변경 요청이 올바르지 않습니다.", usage)
		case "WORK_CHANGE_UNCONFIRMED":
			return unconfirmedChange("프로젝트 또는 목표 저장 결과를 확인할 수 없습니다.", "먼저 변경 결과를 조회하세요. 다시 시도할 때는 같은 입력과 같은 --idempotency-key를 사용하세요.")
		}
	}
	return userAuthErrorFor(args, err)
}

func projectRemoveUsage(kind string) string {
	action := "trash"
	if kind == "milestone" {
		action = "delete"
	}
	return projectArchiveUsage(kind, action) + " [--ack-milestone-deletion] (목표 영구 삭제)"
}
