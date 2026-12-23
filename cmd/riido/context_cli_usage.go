package main

import (
	"fmt"
	"io"
)

// printContextUsage lists the work-context commands shared by root and
// direct internal-command help; internal dispatch is documented separately.
func printContextUsage(w io.Writer) {
	printCompletionUsage(w)
	printConfigUsage(w)
	printWorkspaceUsage(w)
	fmt.Fprintln(w, "  # Riido work context (agents and people; add --json for the envelope)")
	fmt.Fprintln(w, "  "+commentUsage)
	fmt.Fprintln(w, "  "+jobUsage)
	fmt.Fprintln(w, "  "+runRecordUsage)
	fmt.Fprintln(w, "  "+sessionUsage)
	printWorkUsage(w)
	printResourceUsage(w)
	printRepoUsage(w)
	printThreadUsage(w)
	printContextGroupUsage(w)
	printAgentsUsage(w)
	for _, cmd := range sprintWrites {
		fmt.Fprintln(w, "  "+cmd.usage())
	}
	fmt.Fprintln(w, "  "+sprintCurrentUsage+"\n  "+sprintListUsage+"\n  "+sprintGetUsage)
	fmt.Fprintln(w, "  "+backlogSectionsUsage)
	fmt.Fprintln(w, "  "+backlogListUsage)
	for _, cmd := range backlogWrites {
		fmt.Fprintln(w, "  "+cmd.usage())
	}
	fmt.Fprintln(w, "  "+intakeListUsage)
	fmt.Fprintln(w, "  "+intakeGetUsage)
	for _, cmd := range intakeWrites {
		fmt.Fprintln(w, "  "+cmd.usage())
	}
	printMeetingUsage(w)
	printAuthUsage(w)
	fmt.Fprintln(w, "  riido whoami [--json]")
	printDoctorUsage(w)
	fmt.Fprintln(w, "  riido capabilities [--json]")
	printUpdateUsage(w)
}

func printWorkUsage(w io.Writer) {
	fmt.Fprintln(w, "  "+workConvert.usage())
	fmt.Fprintln(w, "  "+workMoveUsage)
	fmt.Fprintln(w, "  "+workBatchUsage)
	fmt.Fprintln(w, "  "+workReceiptUsage)
	for _, action := range []workCommand{workCommandCreate, workCommandUpdate, workCommandStart, workCommandDone, workCommandTrash, workCommandArchive, workCommandRestore} {
		fmt.Fprintln(w, "  "+workChangeUsage[action])
	}
	fmt.Fprintln(w, "  "+deletionPreviewUsage)
	fmt.Fprintln(w, "  "+deletionConfirmationUsage)
	fmt.Fprintln(w, "  보관한 작업은 work list --archived로 찾아 work restore로 복원하세요. 휴지통은 delete-preview로 확인한 한 건씩 승인합니다.")
	for _, k := range []string{"workspace-members", "priorities", "changes", "browse"} {
		fmt.Fprintln(w, "  "+inspectUsage[k])
	}
	fmt.Fprintln(w, "  riido work options <teams|project-teams|projects|milestones> --workspace <ID> [--view full|compact] [--page N] [--limit 1..100] [--json]")
	fmt.Fprintln(w, "  riido work options <members|statuses|labels|priorities|estimates|task-templates> --workspace <ID> --team-id <ID> [--view full|compact] [--page N] [--limit 1..100] [--json]")
	fmt.Fprintln(w, "  riido work options --kinds members,teams --workspace <ID> [--view full] [--json]")
	fmt.Fprintln(w, "    프로젝트·목표의 수정 시각과 보관 여부를 보려면 --with-updated-at를 지정하세요.")
	fmt.Fprintln(w, "  "+workTemplatesUsage)
	fmt.Fprintln(w, "  "+workTemplateGetUsage)
	fmt.Fprintln(w, "  riido work list|mine --workspace <ID> --team-id <ID> [--status-id ID] [--member-id ID] [--label-id ID] [--project-id ID] [--sprint-id ID] [--archived] [--query TEXT] [--start-from DATE] [--start-through DATE] [--due-from DATE] [--due-through DATE] [--timezone IANA] [--sort id|start-asc|start-desc|due-asc|due-desc] [--limit 1..100] [--cursor C] [--json]")
	fmt.Fprintln(w, "  riido work branch <RIID-1234|ID|URL> [--team-id <TEAM-ID>] [--json]")
	fmt.Fprintln(w, "  사용자 모드: riido work get <Riido 작업·프로젝트·목표 URL>. URL의 워크스페이스를 사용하며 해당 환경의 로그인이 필요합니다. 작업 URL은 --work에도 사용할 수 있습니다.")
	fmt.Fprintln(w, "  riido work search --workspace <WORKSPACE-ID> --query <TEXT> [--team-ids IDS] [--project-ids IDS] [--component-types task,subtask,project,milestone] [--is-done true|false] [--include-snippet] [--search-mode all|find] [--cursor C] [--limit N] [--json]   (user live authorized title/key/body search; agent unsupported)")
	fmt.Fprintln(w, "  User work search/get/tree/relations/activity/body/comments/replies: --locator-version 2 --workspace <WORKSPACE-ID> enables native workspace-owned projects/milestones; default 1 keeps the existing API.")
	fmt.Fprintln(w, "  riido work tree <ID> --team-id <TEAM-ID> [--json]   (user live one-hop hierarchy; up to 10 selected children; no pagination)")
	fmt.Fprintln(w, "  riido work <get|list|mine|options|branch|body|tree|relations|comments|replies|activity|search> ...")
	fmt.Fprintln(w, "    riido work get|tree|relations <RIID-1234|ID> [--json]")
	fmt.Fprintln(w, "    riido work get <ID> --team-id <TEAM-ID> [--json [--fields id,title,canEdit | --view compact] [--digest] [--known-digest HASH]] (standalone user API)")
	fmt.Fprintln(w, "    riido work relations <ID> --team-id <TEAM-ID> [--json]   (user live direct relations; no pagination; agent keeps snapshot reads)")
	fmt.Fprintln(w, "    "+workRelationChangeUsage)
	fmt.Fprintln(w, "    연관 작업 등록 예시   riido work relations add RIID-101 RIID-102 --type related-to --workspace <ID> --team-id <ID> --dry-run")
	fmt.Fprintln(w, "    개인 CLI에서 댓글과 답글 읽기")
	fmt.Fprintln(w, "      프로젝트와 목표   riido work comments <ID> --workspace <ID> --locator-version 2")
	fmt.Fprintln(w, "      작업과 하위 작업   riido work comments <ID> --workspace <ID> --team-id <ID> --locator-version 2")
	fmt.Fprintln(w, "      백로그와 대기      위 작업 명령에 각각 --kind backlog 또는 --kind intake를 추가합니다.")
	fmt.Fprintln(w, "      답글              comments 대신 replies를 쓰고 --comment-id <원댓글 ID>를 추가합니다.")
	fmt.Fprintln(w, "    riido work body <ID> --team-id <TEAM-ID> --version <VERSION> [--kind component|backlog|intake] [--part document|description|document_alternate|metadata|comments_page] [--offset N] [--limit BYTES] [--json]")
	fmt.Fprintln(w, "      comments_page: copy contentPage.selector with [--comment-id ID] [--page N] [--comments-limit N]; keep it unchanged while reading byte pages")
	fmt.Fprintln(w, "    riido work comments <RIID-1234|ID> [--cursor C] [--json]   (agent snapshot; --cursor is for legacy 20-item pages; new captured parts use riido context part)")
	fmt.Fprintln(w, "    riido work comments <ID> --team-id <TEAM-ID> [--page N] [--limit N] [--json]   (user API; defaults 1/20)")
	fmt.Fprintln(w, "    riido work replies <ID> --team-id <TEAM-ID> --comment-id <COMMENT-ID> [--json]   (user API; no pagination; agent replies unsupported)")
	fmt.Fprintln(w, "    riido work comments|replies <ID> --kind component|backlog|intake --team-id <TEAM-ID> [--comment-id <PARENT-ID>] [--page N] [--limit N] [--version <VERSION>] [--json]   (user read-scope API; replies need parent ID, page > 1 needs original version)")
	fmt.Fprintln(w, "    riido work activity <ID> --team-id <TEAM-ID> [--page N] [--limit N] [--json]   (live activity; defaults 1/20, limit <= 100; agent mode omits --team-id and uses the active run)")
	fmt.Fprintln(w, "    User component keys: replace <ID> with <RIID-1234>; use --workspace <WORKSPACE-ID> and/or --team-id <TEAM-ID> (configured defaults supported). Both scopes intersect; ID calls still require --team-id.")
	fmt.Fprintln(w, "    Backlog, intake, meeting, team and comment references require IDs.")
	fmt.Fprintln(w, "    riido work search --query TEXT   (user workspace search; agents: riido context get for assigned material, exit 8 on search)")
}

func printContextGroupUsage(w io.Writer) {
	fmt.Fprintln(w, "  riido context get [--work <RIID-1234|ID>] [--budget CHARS] [--json]   (agent runs default to the assigned task)")
	fmt.Fprintln(w, "    Agent data.snapshot_id and captured_at identify the server's assignment snapshot; they are not credentials or live refresh evidence")
	fmt.Fprintln(w, "  riido context get --work <ID> --team-id <TEAM-ID> [--json [--include detail,body,relations,repositories,comments] [--comments-limit N] [--budget-chars N] [--digest] [--known-digest HASH]]")
	fmt.Fprintln(w, "  riido context get --work <RIID-1234> --workspace <WORKSPACE-ID> [--team-id <TEAM-ID>] [--json]   (user key lookup; configured scope defaults supported)")
	fmt.Fprintln(w, "  riido context get --work <KEY|ID> --workspace <WORKSPACE-ID> --locator-version 2 [--json]   (native workspace locator; keep version 2 and workspace on continuations)")
	fmt.Fprintln(w, "  riido context part <SOURCE-ID> --cursor <CURSOR> [--budget CHARS] [--json]   (agent snapshot; one call returns consecutive captured pages of the part, about 48 KiB by default; continue with next_cursor)")
	fmt.Fprintln(w, "  riido context changes --since SNAPSHOT [--budget CHARS] [--json]   (agent captured metadata; needs server support; user mode exit 8; partial/expired: context get recovery; budget overflow exit 9)")
}

func printAgentsUsage(w io.Writer) {
	fmt.Fprintln(w, agentExecutionUsage)
	fmt.Fprintln(w, "  riido agents list --work <ID> --workspace <WORKSPACE-ID> [--cursor C] [--json]   (user mode)")
	fmt.Fprintln(w, "  riido agents show <AGENT-ID> --work <ID> --workspace <WORKSPACE-ID> [--json]   (user mode)")
	fmt.Fprintln(w, "    User work keys: --work <RIID-1234> with --workspace <WORKSPACE-ID> and/or --team-id <TEAM-ID>; configured scope defaults supported. Both scopes intersect. ID calls require workspace and ignore configured team.")
	fmt.Fprintln(w, "    Current visible public agents; 50 per page. Runtime availability is not permission to mention or execute. Requires dedicated server reader activation.")
	fmt.Fprintln(w, "  riido agents list [--cursor C] [--json]   (live: agents the run's requester can see, with work status and connection)")
	fmt.Fprintln(w, "  riido agents show <AGENT-ID> [--json]")
}

func printAuthUsage(w io.Writer) {
	fmt.Fprintln(w, "  riido auth <login|link|transfer|repair|logout|status> [--json]")
	fmt.Fprintln(w, "    User commands except login: --auth-origin browser|desktop overrides config auth_origin once. Default browser; no credential fallback.")
	fmt.Fprintln(w, "    riido auth login [--browser|--desktop] [--reauth]   (PKCE; signed credential helper required)")
	fmt.Fprintln(w, "    riido auth link               (explicit device approval; resumes the original protected request)")
	fmt.Fprintln(w, "    riido auth link --restart     (new approval after confirmed unapproved expiry; preserves login)")
	fmt.Fprintln(w, "    riido auth link --no-input    (receipt recovery only; fails if protected storage requires OS confirmation)")
	fmt.Fprintln(w, "    riido auth repair            (existing key + fresh browser consent; no OAuth login or grant restoration)")
	fmt.Fprintln(w, "    riido auth repair --restart  (explicit new consent after a terminal request; active requests are preserved)")
	fmt.Fprintln(w, "    riido auth repair --no-input (existing receipt recovery only; OS protection still applies)")
	fmt.Fprintln(w, "    riido auth transfer [--repair] [--restart] [--no-input] (resume the current device transfer or reconcile its receipt after logout)")
	fmt.Fprintln(w, "    --desktop requires compatible Riido Desktop login; --with-token is unsupported (exit 8)")
	fmt.Fprintln(w, "    secrets are never accepted as arguments; browser login remains independent of Desktop")
}

func printMeetingUsage(w io.Writer) {
	fmt.Fprintln(w, "  "+meetingTemplatesUsage)
	fmt.Fprintln(w, "  "+meetingOnceUsage)
	fmt.Fprintln(w, "  "+meetingRepeatUsage)
	fmt.Fprintln(w, "  "+meetingCardsUsage)
	fmt.Fprintln(w, "  "+meetingLinksUsage)
	for _, entry := range meetingEditCommands {
		fmt.Fprintln(w, "  "+entry.usage)
	}
	for _, entry := range meetingChangeCommands {
		fmt.Fprintln(w, "  "+entry.usage)
	}
	fmt.Fprintln(w, "  "+meetingDeleteUsage)
	for _, sub := range inboxHelp() {
		fmt.Fprintln(w, "  "+sub.usage)
	}
	for _, sub := range documentHelp() {
		fmt.Fprintln(w, "  "+sub.usage)
	}
	fmt.Fprintln(w, "  riido meeting list --workspace <ID> --team-id <ID> [--query TEXT] [--from DATE|RFC3339] [--until DATE|RFC3339] [--calendar] [--view full|compact] [--page N] [--limit N] [--json]   (personal team meeting search, dates or precise instants, up to 100 per page)")
	fmt.Fprintln(w, "  riido meeting list [--work <RIID-1234|ID>] [--budget CHARS] [--json]   (snapshot metadata; defaults to the assigned task)")
	fmt.Fprintln(w, "  riido meeting list --work <ID> --team-id <TEAM-ID> [--json]   (user API; selected direct meetings, maximum 5; summaries only)")
	fmt.Fprintln(w, "  riido meeting list --work <RIID-1234> --workspace <WORKSPACE-ID> [--team-id <TEAM-ID>] [--json]   (user key lookup; configured scope defaults supported)")
	fmt.Fprintln(w, "  riido meeting get <MEETING-ID> [--budget CHARS] [--json]   (captured document body)")
	fmt.Fprintln(w, "  riido meeting get <MEETING-ID> --team-id <TEAM-ID> [--cursor C] [--limit N] [--json]   (user API; details, body and board; default 100 cards, maximum 200)")
	fmt.Fprintln(w, "  미팅 답글 조회   riido meeting comments <MEETING-ID> --team-id <ID> --comment-id <원댓글 ID>")
	fmt.Fprintln(w, "  연관 작업 등록   riido meeting work-link <MEETING-ID> --work-id <ID> --workspace <ID> --team-id <ID> --dry-run")
	fmt.Fprintln(w, "  riido meeting comments <MEETING-ID> --team-id <TEAM-ID> [--comment-id PARENT-ID] [--page N] [--limit N] [--version VERSION] [--json]   (user API; default 20, maximum 100; page > 1 requires original version)")
	fmt.Fprintln(w, "  riido meeting body <MEETING-ID> --team-id <TEAM-ID> --version <VERSION> [--part document|description|document_alternate|metadata|comments_page|board_page] [--offset N] [--limit BYTES] [--json]")
	fmt.Fprintln(w, "    comments_page: copy contentPage.selector with [--comment-id PARENT-ID] [--page N] [--comments-limit N]; keep it unchanged while reading byte pages")
	fmt.Fprintln(w, "    board_page: copy contentPage.selector with [--board-cursor CURSOR] [--board-limit N]; keep it unchanged while reading byte pages")
}

func printDoctorUsage(w io.Writer) {
	fmt.Fprintln(w, "  riido project create --workspace <ID> --title <TEXT> [--dry-run|--confirm --idempotency-key <KEY>]")
	fmt.Fprintln(w, "  riido project edit <ID> --workspace <ID> --expected-updated-at <TIME> [--title <TEXT>] [본문 옵션] [일정 옵션] [--dry-run|--confirm --idempotency-key <KEY>]")
	fmt.Fprintln(w, "  riido project restore <ID> --workspace <ID> --expected-updated-at <TIME> [--dry-run|--confirm --idempotency-key <KEY>]")
	fmt.Fprintln(w, "  "+projectRemoveUsage("project"))
	fmt.Fprintln(w, "  "+projectRemoveUsage("milestone"))
	fmt.Fprintln(w, "  riido project archive <ID> --workspace <ID> --expected-updated-at <TIME> [--dry-run|--confirm --idempotency-key <KEY>]")
	fmt.Fprintln(w, "  riido milestone create --workspace <ID> --title <TEXT> --project-id <ID> [--dry-run|--confirm --idempotency-key <KEY>]")
	fmt.Fprintln(w, "  riido milestone edit <ID> --workspace <ID> --expected-updated-at <TIME> [--title <TEXT>] [본문 옵션] [일정 옵션] [--dry-run|--confirm --idempotency-key <KEY>]")
	fmt.Fprintln(w, "  riido milestone restore <ID> --workspace <ID> --expected-updated-at <TIME> [--dry-run|--confirm --idempotency-key <KEY>]")
	fmt.Fprintln(w, "  riido milestone archive <ID> --workspace <ID> --expected-updated-at <TIME> [--dry-run|--confirm --idempotency-key <KEY>]")
	fmt.Fprintln(w, "  riido setup [--check] [provider] (AI 도구 선택·설치 상태 확인)")
	fmt.Fprintln(w, "  riido doctor --usage [--request-id <ID>] [--json]   (opt-in local diagnostics, RIIDO_CLI_DIAGNOSTICS_DIR)")
	fmt.Fprintln(w, "  riido doctor [--check-api] [--no-input] [--timeout DURATION] [--json]   (--check-api verifies user Whoami; agent API check is unsupported)")
}
