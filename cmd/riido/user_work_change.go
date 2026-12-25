package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/teamswyg/riido-daemon/internal/cliui"
	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/standalonecli"
	"github.com/teamswyg/riido-daemon/internal/userapi"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

var workChangeID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

var workRequestKey = regexp.MustCompile(`^[A-Za-z0-9._-]{1,128}$`)

var workChangeUsage = map[workCommand]string{
	workCommandTrash:   "riido work trash <KEY|ID> --workspace <ID> --team-id <ID> [--dry-run | --confirm --idempotency-key <KEY>] (하위 작업 포함)",
	workCommandArchive: "riido work archive <KEY|ID> --workspace <ID> --team-id <ID> [--idempotency-key <KEY>] [--dry-run]",
	workCommandRestore: "riido work restore <KEY|ID> --workspace <ID> --team-id <ID> [--idempotency-key <KEY>] [--dry-run]",
	workCommandCreate:  "riido work create --title <TEXT> [--return-component-data true|false] --workspace <ID> --team-id <ID> [--description <TEXT> | --description-file <PATH|-> | --template-id <ID>] [--input-format markdown|html] [--board-order N] [--is-template] [--at-once | --project-id ID | --milestone-id ID] [--prompt] [--parent <KEY|URL|ID>] [--start-date YYYY-MM-DD] [--end-date YYYY-MM-DD] [--timezone <IANA>] [--member-ids <IDs>] [--label-ids <IDs>] [--priority-id <ID> --priority-score <NUMBER>] [--status-id <ID>] [--idempotency-key <KEY>] [--dry-run] (초기 상태는 --status-id 하나로 지정하며 하위 작업 순서는 서버에서 결정합니다)",
	workCommandUpdate:  "riido work update <KEY|ID> [--attributes JSON] [--project-id ID | --milestone-id ID | --clear-project | --clear-milestone] [--metadata-description <TEXT> | --clear-metadata-description] [--cancellation-reason <TEXT>] [--return-component-data true|false] [--clear-parent] [--component-order N] [--board-order N] [--input-format markdown|html] [--return-content true|false] --workspace <ID> --team-id <ID> [--title <TEXT>] [(--description <MARKDOWN> | --description-file <PATH|->) --expected-revision <SHA256>] [--prompt] [--parent <KEY|URL|ID>] [--start-date YYYY-MM-DD | --clear-start-date] [--end-date YYYY-MM-DD | --clear-end-date] [--timezone <IANA>] [--estimate <N> | --clear-estimate] [--urgent low|medium|high|critical|0] [--importance 0..32767] [--add-member <NAME>] [--remove-member <NAME>] [--add-label <NAME>] [--remove-label <NAME>] [--member-ids <IDs>] [--label-ids <IDs>] [(--priority-id <ID> | --component-priority-id <ROW-ID>) --priority-score <NUMBER>] [--status-id <ID>] [--idempotency-key <KEY>] [--dry-run]",
	workCommandStart:   "riido work start <KEY|ID> --workspace <ID> --team-id <ID> [--status-id <ID>] [--idempotency-key <KEY>] [--dry-run]",
	workCommandDone:    "riido work done <KEY|ID> --workspace <ID> --team-id <ID> [--status-id <ID>] [--idempotency-key <KEY>] [--dry-run]",
}

type workChangePreview struct {
	targetRequest, parentRequest userapi.WorkReferenceRequest
	Action                       workCommand         `json:"action"`
	WorkspaceID                  string              `json:"workspaceId"`
	TeamID                       string              `json:"teamId"`
	Parent                       string              `json:"parent,omitempty"`
	Reference                    string              `json:"reference,omitempty"`
	Changes                      userauth.WorkFields `json:"changes"`
	Atomic                       bool                `json:"atomic,omitempty"`
	DryRun                       bool                `json:"dryRun"`
}

func (c contextIO) runUserWorkChange(action workCommand, raw []string) error {
	id := contextcli.NewRequestID()
	usage := workChangeUsage[action]
	fields := []string{"--team-id", "--idempotency-key"}
	if action != workCommandArchive && action != workCommandRestore && action != workCommandTrash {
		fields = append(fields, "--status-id")
	}
	create := action == workCommandCreate
	edit := action == workCommandUpdate
	if create {
		fields = append(fields, "--template-id")
	}
	if create || edit {
		fields = append(fields, "--project-id", "--milestone-id", "--input-format", "--board-order", "--return-component-data")
		if edit {
			fields = append(fields, "--component-priority-id", "--attributes", "--component-order", "--return-content", "--metadata-description", "--cancellation-reason")
		}
		fields = append(fields, "--parent", "--title", "--description", "--description-file", "--start-date", "--end-date", "--timezone", "--member-ids", "--label-ids", "--priority-id", "--priority-score")
	}
	bools := []string{"--dry-run"}
	if create {
		bools = append(bools, "--at-once", "--is-template")
	}
	if action == workCommandTrash {
		bools = append(bools, "--confirm")
	}
	if create || edit {
		bools = append(bools, "--prompt")
	}
	if edit {
		fields = append(fields, "--urgent", "--importance", "--expected-revision", "--estimate", "--add-member", "--remove-member", "--add-label", "--remove-label")
		bools = append(bools, "--clear-project", "--clear-milestone", "--clear-metadata-description", "--clear-parent", "--clear-estimate", "--clear-start-date", "--clear-end-date")
	}
	args, cliErr := c.parseArgs(raw, contextcli.ArgSpec{UseWorkspace: true, MaxPositionals: 1, Values: fields, Bools: bools, RepeatValues: []string{"--add-member", "--remove-member", "--add-label", "--remove-label"}, UniqueValues: []string{"--attributes", "--project-id", "--milestone-id", "--metadata-description", "--cancellation-reason", "--return-component-data", "--urgent", "--importance", "--expected-revision", "--template-id", "--parent", "--description", "--description-file", "--start-date", "--end-date", "--timezone"}})
	if cliErr != nil {
		return c.fail(wantsJSON(raw), id, cliErr)
	}
	if args.Help {
		fmt.Fprintln(c.stderr, usage)
		return nil
	}
	fail := func(message string) error {
		return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodeUsage, message, usage))
	}
	if c.environment().Mode == contextcli.ModeAgent {
		return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodeUnsupported, "사용자 CLI에서 사용할 수 있습니다", usage))
	}
	if !workChangeID.MatchString(args.Workspace) || !workChangeID.MatchString(args.Value("--team-id")) {
		return fail("대상 워크스페이스와 팀 ID가 필요합니다")
	}
	if action == workCommandTrash && (args.Bool("--dry-run") == args.Bool("--confirm") || args.Bool("--confirm") && !args.HasValue("--idempotency-key")) {
		return fail("하위 작업도 휴지통으로 이동합니다. --dry-run 또는 --confirm과 중복 방지 키를 지정하세요.")
	}
	if args.Bool("--prompt") && (args.Value("--description-file") != "-" || args.NoInput) {
		return fail("--prompt는 --description-file - 로 본문을 읽는 대화형 실행에서만 사용하세요")
	}
	plan := workChangePreview{Action: action, WorkspaceID: args.Workspace, TeamID: args.Value("--team-id"), DryRun: true}
	if create {
		if len(args.Positionals) != 0 || strings.TrimSpace(args.Value("--title")) == "" {
			return fail("새 작업의 제목이 필요합니다")
		}
	} else {
		if len(args.Positionals) != 1 {
			return fail("기존 작업의 키 또는 ID가 필요합니다")
		}
		ref, err := workChangeReference(args, args.Positionals[0])
		if err != nil {
			return c.fail(args.JSON, id, err)
		}
		plan.Reference, plan.targetRequest = ref.Reference, ref
	}
	if args.HasValue("--title") {
		title := args.Value("--title")
		if strings.TrimSpace(title) == "" || len(title) > userauth.MaxChangeBytes || strings.ContainsRune(title, 0) {
			return fail("제목은 비워 둘 수 없습니다")
		}
		plan.Changes.Title = &title
	}
	if !validComponentReturn(args) {
		return fail("--return-component-data는 true 또는 false로 지정하세요")
	}
	plan.Changes.MetadataDescription, plan.Changes.ClearMetadataDescription = componentMetadata(args)
	if !userauth.ValidMetadataDescription(plan.Changes.MetadataDescription, plan.Changes.ClearMetadataDescription) {
		return fail("설명 속성을 입력하거나 해제하는 옵션 중 하나만 지정하고 UTF-8 1 MiB 이하의 값을 입력하세요")
	}
	if args.HasValue("--cancellation-reason") {
		reason := args.Value("--cancellation-reason")
		if !args.HasValue("--status-id") || strings.TrimSpace(reason) == "" || !userauth.ValidMetadataDescription(&reason, false) {
			return fail("취소 상태 ID와 비어 있지 않은 취소 사유를 함께 지정하세요")
		}
		plan.Changes.CancellationReason = &reason
	}
	plan.Changes.IsTemplate = args.Bool("--is-template")
	plan.Changes.AtOnce = args.Bool("--at-once")
	plan.Changes.ClearProject = args.Bool("--clear-project")
	plan.Changes.ClearMilestone = args.Bool("--clear-milestone")
	parents := 0
	if plan.Changes.ClearProject {
		parents++
	}
	if plan.Changes.ClearMilestone {
		parents++
	}
	for flag, dst := range map[string]**string{"--project-id": &plan.Changes.ProjectID, "--milestone-id": &plan.Changes.MilestoneID} {
		if args.HasValue(flag) {
			v := args.Value(flag)
			if !workChangeID.MatchString(v) {
				return fail("상위 ID를 확인하세요")
			}
			*dst = &v
			parents++
		}
	}
	if args.HasValue("--parent") {
		parents++
	}
	if plan.Changes.AtOnce {
		parents++
	}
	if parents > 1 || plan.Changes.AtOnce && plan.Changes.IsTemplate {
		return fail("상위 항목과 동시 생성 옵션을 확인하세요")
	}
	for flag, dst := range map[string]**int{"--board-order": &plan.Changes.BoardOrder, "--component-order": &plan.Changes.ComponentOrder} {
		if args.HasValue(flag) {
			v, e := strconv.ParseInt(args.Value(flag), 10, 32)
			if e != nil || edit && v < 0 {
				return fail("정렬 순서를 확인하세요")
			}
			n := int(v)
			*dst = &n
		}
	}
	if args.HasValue("--input-format") {
		v := args.Value("--input-format")
		if v != "html" && v != "markdown" || !args.HasValue("--description") && !args.HasValue("--description-file") {
			return fail("본문과 입력 형식을 확인하세요")
		}
		plan.Changes.InputFormat = &v
	}
	if args.HasValue("--template-id") {
		id := args.Value("--template-id")
		if !workChangeID.MatchString(id) || args.HasValue("--description") || args.HasValue("--description-file") {
			return fail("템플릿 ID를 확인하세요. 템플릿과 직접 작성한 본문은 함께 사용할 수 없습니다")
		}
		plan.Changes.TemplateID = &id
	}
	if edit {
		body := args.HasValue("--description") || args.HasValue("--description-file")
		if body && !args.HasValue("--expected-revision") {
			return fail("본문을 편집하기 전에 document get <작업-ID> --kind component --team-id <팀-ID> --json으로 읽은 data.revision을 --expected-revision에 넣으세요")
		}
		if args.HasValue("--expected-revision") {
			if !body || !userauth.ValidWorkRevision(args.Value("--expected-revision")) {
				return fail("--expected-revision은 본문을 수정할 때만 편집 전 revision(소문자 16진수 64자)으로 지정하세요")
			}
			plan.Changes.ExpectedBodyRevision = args.Value("--expected-revision")
		}
	}
	if args.HasValue("--description") && args.HasValue("--description-file") {
		return fail("--description과 --description-file 중 하나만 지정하세요")
	}
	if args.HasValue("--description") {
		description := args.Value("--description")
		plan.Changes.Description = &description
	}
	if args.HasValue("--description-file") {
		description, err := readWorkDescription(args.Value("--description-file"), c.stdin)
		if err != nil {
			return fail(err.Error())
		}
		plan.Changes.Description = &description
	}
	if plan.Changes.Description != nil && len(*plan.Changes.Description) > maxWorkDescriptionBytes {
		return fail("작업 본문은 1 MiB 이하여야 합니다")
	}
	if !validContentReturn(args, plan.Changes.Description) {
		return fail("본문을 편집할 때 --return-content true 또는 false를 지정하세요.")
	}
	if err := parseWorkDates(args, &plan.Changes); err != nil {
		return fail(err.Error())
	}
	if args.HasValue("--urgent") {
		v := args.Value("--urgent")
		switch v {
		case "low", "medium", "high", "critical", "0":
			plan.Changes.Urgent = &v
		default:
			return fail("긴급도는 low, medium, high, critical 중 하나입니다. 해제하려면 0을 지정하세요")
		}
	}
	if args.HasValue("--importance") {
		v, err := strconv.Atoi(args.Value("--importance"))
		if err != nil || v < 0 || v > 32767 {
			return fail("중요도는 0~32767로 지정하세요. 0은 해제합니다")
		}
		plan.Changes.Importance = &v
	}
	plan.Changes.ClearEstimate = args.Bool("--clear-estimate")
	if args.HasValue("--estimate") {
		value, err := strconv.ParseInt(args.Value("--estimate"), 10, 32)
		if err != nil || value < 0 || plan.Changes.ClearEstimate {
			return fail("추정치는 0 이상의 정수로 지정하세요. 해제하려면 --clear-estimate만 사용하세요.")
		}
		estimate := int(value)
		plan.Changes.Estimate = &estimate
	}
	if err := readWorkAttributes(args, &plan.Changes); err != nil {
		return fail(err.Error())
	}
	if args.HasValue("--status-id") {
		status := args.Value("--status-id")
		if !workChangeID.MatchString(status) {
			return fail("상태 ID를 확인하세요")
		}
		plan.Changes.StatusID = &status
	}
	if edit && plan.Changes.HasProjectChange() && plan.Changes.Description != nil {
		return fail("본문은 소속 변경과 따로 요청하세요")
	}
	if edit && plan.Changes.HasDates() && (plan.Changes.Description != nil || plan.Changes.HasAssignments() || plan.Changes.PriorityID != nil) {
		return fail("날짜 변경은 다른 항목과 별도로 요청하세요")
	}
	plan.Changes.ClearParent = args.Bool("--clear-parent")
	if edit && (args.HasValue("--parent") || plan.Changes.ClearParent) {
		if args.HasValue("--parent") && plan.Changes.ClearParent || plan.Changes.HasProjectChange() {
			return fail("상위 작업, 프로젝트, 목표 중 변경할 소속을 하나만 지정하세요")
		}
		if plan.Changes.Description != nil || plan.Changes.HasAssignments() || plan.Changes.PriorityID != nil {
			return fail("상위 작업 변경과 본문·참여자·태그·우선순위 변경은 따로 요청하세요")
		}
	}
	if args.HasValue("--parent") {
		parent, err := workChangeReference(args, args.Value("--parent"))
		if err != nil {
			return c.fail(args.JSON, id, err)
		}
		if parent.Reference == plan.Reference {
			return fail("작업을 자기 자신의 하위 작업으로 옮길 수 없습니다")
		}
		plan.Parent, plan.parentRequest = parent.Reference, parent
	}
	if message := applyTemplateTaskSettings(args, &plan.Changes); message != "" {
		return fail(message)
	}
	if edit && plan.Parent == "" && plan.Changes == (userauth.WorkFields{}) {
		return fail("변경할 값을 지정하세요")
	}
	if edit && plan.Changes.HasPlanning() && (plan.Changes.Description != nil || plan.Changes.HasAssignments() || plan.Changes.PriorityID != nil) {
		return fail("일정·추정치 변경과 본문·참여자·태그·우선순위 변경은 별도로 요청하세요")
	}
	if edit && (plan.Changes.MetadataDescription != nil || plan.Changes.ClearMetadataDescription || plan.Changes.Title != nil || plan.Changes.StatusID != nil) && (plan.Changes.Description != nil || plan.Changes.HasAssignments() || plan.Changes.PriorityID != nil) {
		return fail("제목·상태·설명 속성 변경과 본문·참여자·태그·우선순위 변경은 별도로 요청하세요")
	}
	key := id
	if args.HasValue("--idempotency-key") {
		key = args.Value("--idempotency-key")
		if !workRequestKey.MatchString(key) {
			return fail("중복 방지 키는 영문, 숫자, 마침표, 밑줄, 하이픈으로 1~128자까지 지정하세요")
		}
	}
	if edit && repeatedDelta(args) {
		if plan.Changes != (userauth.WorkFields{AddMember: plan.Changes.AddMember, RemoveMember: plan.Changes.RemoveMember, AddLabel: plan.Changes.AddLabel, RemoveLabel: plan.Changes.RemoveLabel}) {
			return fail("참여자와 태그를 여러 개 변경할 때는 다른 항목을 따로 요청하세요")
		}
		steps := []workEditStep{}
		for _, kind := range []string{"member", "label"} {
			seen := map[string]bool{}
			// Preserve label_N retry keys from previous CLI versions.
			actions := []string{"add", "remove"}
			if kind == "member" {
				actions = []string{"remove", "add"}
			}
			for _, action := range actions {
				op := "--" + action + "-" + kind
				for _, v := range args.Repeated[op] {
					selector := strings.TrimPrefix(v, "id:")
					if seen[selector] || !validWorkSelector(v) {
						return fail("중복되지 않는 이름 또는 ID를 지정하세요")
					}
					seen[selector] = true
					var change userauth.WorkFields
					switch op {
					case "--add-member":
						change.AddMember = &v
					case "--remove-member":
						change.RemoveMember = &v
					case "--add-label":
						change.AddLabel = &v
					case "--remove-label":
						change.RemoveLabel = &v
					}
					steps = append(steps, workEditStep{Name: fmt.Sprintf("%s_%d", kind, len(steps)+1), Changes: change, Status: "not_attempted"})
				}
			}
		}
		return c.submitWorkEditParts(id, args, plan, key, steps)
	}
	plan.Atomic = edit
	if !args.Bool("--dry-run") {
		return c.submitWorkChange(id, args, plan, key)
	}
	return c.succeed(args.JSON, contextcli.NewEnvelope(id, plan), func(w io.Writer, _ any) {
		fmt.Fprintf(w, "입력 미리보기 · %s · 워크스페이스 %s · 팀 %s", action, cliui.Safe(plan.WorkspaceID), cliui.Safe(plan.TeamID))
		if plan.Reference != "" {
			fmt.Fprintf(w, " · %s", cliui.Safe(plan.Reference))
		}
		if plan.Parent != "" {
			fmt.Fprintf(w, " · 상위 작업 %s", cliui.Safe(plan.Parent))
		}
		fmt.Fprintln(w)
		writeWorkFields(w, plan.Changes)
	})
}

// writeWorkFields previews the request with real line breaks. The body is shown
// as its own section because JSON would print its line breaks as \n.
func writeWorkFields(w io.Writer, fields userauth.WorkFields) {
	description := fields.Description
	fields.Description = nil
	body, err := json.MarshalIndent(fields, "", "  ")
	if err != nil {
		fmt.Fprintln(w, "변경 내용을 표시할 수 없습니다.")
		return
	}
	for line := range strings.SplitSeq(string(body), "\n") {
		fmt.Fprintln(w, cliui.Safe(line))
	}
	if description != nil {
		writeViewSection(w, humanTerminal(w), "본문", *description)
	}
}

func (c contextIO) submitWorkChange(id string, args contextcli.Args, plan workChangePreview, key string) error {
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
	var receipt *userauth.DocumentReceipt
	if plan.Action == workCommandUpdate && plan.Changes.Description != nil {
		ctx, receipt = userauth.WithDocumentReceipt(ctx, args.Value("--return-content") == "true")
	}
	ctx, component := userauth.WithComponentReceipt(ctx, plan.Action == workCommandArchive || plan.Action == workCommandRestore || (plan.Action == workCommandCreate || plan.Action == workCommandUpdate) && args.Value("--return-component-data") != "false")
	workID, err := service.ChangeWork(ctx, strings.ToUpper(string(plan.Action)), plan.WorkspaceID, plan.TeamID, key, plan.targetRequest, plan.parentRequest, plan.Changes)
	return c.finishWorkChangeWithReceipt(id, args, workChangeUsage[plan.Action], plan.WorkspaceID, plan.TeamID, key, workID, receipt, component, err)
}

func (c contextIO) finishWorkChange(id string, args contextcli.Args, usage, workspace, team, key, workID string, err error) error {
	return c.finishWorkChangeWithReceipt(id, args, usage, workspace, team, key, workID, nil, nil, err)
}

func (c contextIO) finishWorkChangeWithReceipt(id string, args contextcli.Args, usage, workspace, team, key, workID string, receipt *userauth.DocumentReceipt, component *userauth.ComponentReceipt, err error) error {
	if err != nil {
		var selection *standalonecli.WorkOptionError
		if errors.As(err, &selection) {
			return c.fail(args.JSON, id, workSelectionError(selection, workspace, team))
		}
		var apiErr *userauth.Error
		if errors.As(err, &apiErr) {
			switch apiErr.Code {
			case "WORK_CHANGE_UNCONFIRMED":
				return c.fail(args.JSON, id, unconfirmedChange("작업 저장 결과를 확인할 수 없습니다. 다시 저장하기 전에 아래 명령으로 결과를 조회하세요.", workReceiptFollowUp(args, workspace, team, key)))
			case "WORK_CHANGE_NOT_FOUND":
				return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodeNotFound, "작업 또는 템플릿을 찾을 수 없습니다", "워크스페이스·팀·대상 ID와 work templates 목록을 확인하세요"))
			case "WORK_CHANGE_DENIED":
				return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodePermissionDenied, "작업 변경 요청이 거절되었습니다", "계정과 팀 권한을 확인하세요. 권한이 있다면 워크스페이스 요금제와 사용 한도도 확인하세요"))
			case "WORK_CHANGE_CONFLICT":
				return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodeConflict, "작업이 변경됐거나 이미 사용한 요청 키입니다", "본문은 document get으로 다시 읽고 변경을 합치세요. 같은 키로 이미 저장했는지는 work receipt로 확인하세요"))
			case "WORK_CHANGE_INVALID":
				return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodeUsage, "작업 입력과 팀 상태를 확인하세요", usage))
			}
		}
		return c.fail(args.JSON, id, userAuthErrorFor(args, err))
	}
	result := map[string]any{"workId": workID, "idempotencyKey": key}
	if usage == workChangeUsage[workCommandUpdate] {
		result["atomic"] = true
	}
	receipt.AddTo(result)
	component.AddTo(result)
	attachSavedLink(args, result)
	return c.succeed(args.JSON, contextcli.NewEnvelope(id, result), func(w io.Writer, _ any) { fmt.Fprintln(w, workID) })
}

func readWorkAttributes(args contextcli.Args, fields *userauth.WorkFields) error {
	if args.HasValue("--priority-id") || args.HasValue("--component-priority-id") || args.HasValue("--priority-score") {
		priorityID := args.Value("--priority-id")
		if args.HasValue("--component-priority-id") {
			if args.HasValue("--priority-id") {
				return fmt.Errorf("팀 우선순위와 작업 점수 행 ID 중 하나만 지정하세요")
			}
			fields.PriorityIsRow = true
			priorityID = args.Value("--component-priority-id")
		}
		score, err := strconv.ParseFloat(args.Value("--priority-score"), 64)
		if !workChangeID.MatchString(priorityID) || err != nil || math.IsNaN(score) || math.IsInf(score, 0) || score < 0 || score > 5 {
			return fmt.Errorf("우선순위 ID와 0~5 사이의 점수를 함께 지정하세요")
		}
		fields.PriorityID, fields.PriorityScore = &priorityID, &score
	}
	for _, field := range []struct {
		flag   string
		target **[]string
	}{{"--member-ids", &fields.MemberIDs}, {"--label-ids", &fields.LabelIDs}} {
		if !args.HasValue(field.flag) {
			continue
		}
		values := []string{}
		if v := args.Value(field.flag); v != "" {
			for id := range strings.SplitSeq(v, ",") {
				if !workChangeID.MatchString(id) || slices.Contains(values, id) {
					return fmt.Errorf("%s의 ID가 잘못됐거나 중복됐습니다", field.flag)
				}
				values = append(values, id)
			}
		}
		*field.target = &values
	}
	for _, field := range []struct {
		flag   string
		target **string
	}{
		{"--add-member", &fields.AddMember},
		{"--remove-member", &fields.RemoveMember},
		{"--add-label", &fields.AddLabel},
		{"--remove-label", &fields.RemoveLabel},
	} {
		if !args.HasValue(field.flag) {
			continue
		}
		value := args.Value(field.flag)
		if !validWorkSelector(value) {
			return fmt.Errorf("이름 또는 id:<ID>를 지정하세요")
		}
		*field.target = &value
	}
	for _, group := range []struct {
		replacement *[]string
		add, remove *string
	}{
		{fields.MemberIDs, fields.AddMember, fields.RemoveMember},
		{fields.LabelIDs, fields.AddLabel, fields.RemoveLabel},
	} {
		if group.replacement != nil && (group.add != nil || group.remove != nil) {
			return fmt.Errorf("같은 항목의 전체 목록 교체와 이름 추가·제거는 따로 실행하세요")
		}
		if group.add != nil && group.remove != nil && *group.add == *group.remove {
			return fmt.Errorf("같은 항목을 동시에 추가하고 제거할 수 없습니다")
		}
	}
	return nil
}

func validComponentReturn(args contextcli.Args) bool {
	return !args.HasValue("--return-component-data") || args.Value("--return-component-data") == "true" || args.Value("--return-component-data") == "false"
}

func componentMetadata(args contextcli.Args) (*string, bool) {
	var v *string
	if args.HasValue("--metadata-description") {
		text := args.Value("--metadata-description")
		v = &text
	}
	return v, args.Bool("--clear-metadata-description")
}

func validWorkSelector(value string) bool {
	return strings.TrimSpace(value) != "" && len(value) <= 512 && strings.IndexFunc(value, unicode.IsControl) < 0 && value != "name:" && (!strings.HasPrefix(value, "id:") || workChangeID.MatchString(value[3:]))
}

func repeatedDelta(args contextcli.Args) bool {
	for _, flag := range []string{"--add-member", "--remove-member", "--add-label", "--remove-label"} {
		if len(args.Repeated[flag]) > 1 {
			return true
		}
	}
	return false
}

func workSelectionError(selection *standalonecli.WorkOptionError, workspace, team string) *contextcli.CLIError {
	next := fmt.Sprintf("riido work options %s --workspace %s --team-id %s 로 목록을 조회하고 id:<ID>를 지정하세요", selection.Kind, workspace, team)
	return contextcli.Fail(contextcli.CodeUsage, selection.Error(), next)
}

func applyTemplateTaskSettings(args contextcli.Args, fields *userauth.WorkFields) string {
	if !args.HasValue("--attributes") {
		return ""
	}
	attrs, ok := userauth.ParseCLIAttributes("work.update", args.Value("--attributes"))
	if !ok {
		return "작업 템플릿의 dueOffsetDays 또는 templateParticipantPreset·templateParticipantIds 쌍을 JSON으로 지정하세요"
	}
	if fields.Description != nil || fields.HasAssignments() || fields.PriorityID != nil {
		return "템플릿 설정과 본문·참여자·태그·우선순위 변경은 따로 요청하세요"
	}
	fields.Attributes = &attrs
	return ""
}
