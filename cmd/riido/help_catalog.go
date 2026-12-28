package main

// commandHelp is the curated, person-facing help for one user command. The
// complete legacy usage (agent modes and every flag) stays in `riido help --all`.
type commandHelp struct {
	name     string
	summary  string
	usage    string
	notes    []string
	subs     []subHelp
	flags    []helpEntry
	examples []string
}

type subHelp struct {
	name    string
	summary string
	usage   string
	flags   []helpEntry
	example string
}

func (c commandHelp) sub(name string) *subHelp {
	for i := range c.subs {
		if c.subs[i].name == name {
			return &c.subs[i]
		}
	}
	return nil
}

var (
	jsonFlag      = helpEntry{"--json", "스크립트용 JSON 출력"}
	workFlag      = helpEntry{"--work <RIID-1234|ID>", "대상 작업"}
	workspaceFlag = helpEntry{"--workspace <ID>", "워크스페이스 (기본값: riido workspace use)"}
	teamFlag      = helpEntry{"--team-id <ID>", "팀 (작업 ID로 조회할 때 필요)"}
	pageFlags     = []helpEntry{{"--page <N>", "페이지 (기본 1)"}, {"--limit <N>", "한 번에 볼 개수 (기본 20, 최대 100)"}}
	keyNote       = "작업 키(RIID-1234)로 조회하려면 워크스페이스나 팀이 필요해요. riido workspace use <ID>로 기본값을 저장하면 생략할 수 있어요."
)

var commandHelpCatalog = map[string]commandHelp{
	"auth": {
		name: "auth", summary: "Riido 계정 로그인과 이 기기 연결을 관리합니다.",
		usage: "riido auth <명령> [옵션]",
		notes: []string{"로그인 정보는 macOS 키체인 같은 OS 보호 저장소에만 보관해요."},
		subs: []subHelp{
			{"login", "현재 계정을 확인하거나 로그인합니다.", "riido auth login [--browser | --desktop] [--reauth]", []helpEntry{{"--reauth", "기존 승인을 쓰지 않고 새로 로그인"}, {"--browser", "브라우저에서 로그인 (기본)"}, {"--desktop", "Riido 앱에 로그인된 계정으로 로그인"}}, "riido auth login"},
			{"status", "로그인 상태를 확인합니다.", "riido auth status", nil, "riido auth status"},
			{"logout", "로그아웃하고 저장된 로그인을 지웁니다.", "riido auth logout", nil, "riido auth logout"},
			{"link", "이 CLI를 Riido 앱(이 기기)과 연결합니다.", "riido auth link [--restart] [--no-input]", []helpEntry{{"--restart", "만료된 미승인 요청을 새 승인 요청으로 교체"}, {"--no-input", "확인 창 없이 이전 승인만 이어받기"}}, "riido auth link"},
			{"repair", "보호 저장소를 복구합니다. 브라우저에서 다시 동의해요.", "riido auth repair [--restart] [--no-input]", []helpEntry{{"--restart", "끝난 요청 대신 새로 동의 시작"}, {"--no-input", "확인 창 없이 기존 영수증만 복구"}}, "riido auth repair"},
			{"transfer", "현재 기기로 연결을 전환하거나 진행 중인 전환을 복구합니다.", "riido auth transfer [--repair] [--restart] [--no-input]", []helpEntry{{"--repair", "기존 설치 키와 새 사용자 승인으로 전환 복구"}, {"--restart", "만료되거나 거절된 복구 승인 다시 요청"}, {"--no-input", "기존 요청 상태 확인"}}, "riido auth transfer"},
		},
		flags:    []helpEntry{{"--auth-origin <browser|desktop>", "이번 실행만 로그인 방식 지정"}, jsonFlag},
		examples: []string{"riido auth login", "riido auth status"},
	},
	"whoami": {
		name: "whoami", summary: "지금 로그인한 계정을 보여줍니다.", usage: "riido whoami [옵션]",
		flags: []helpEntry{jsonFlag}, examples: []string{"riido whoami"},
	},
	"update": {
		name: "update", summary: "CLI를 설치한 채널(정식·staging)의 최신 버전으로 업데이트합니다.", usage: "riido update [옵션]",
		notes:    []string{"설치 스크립트로 설치한 CLI만 업데이트해요. Riido 앱에 포함된 CLI는 앱을 업데이트하세요.", "riido는 정식, riido-staging은 staging 채널을 따라요."},
		flags:    []helpEntry{{"--check", "설치하지 않고 새 버전이 있는지만 확인"}, {"--channel <staging|latest>", "받을 채널 (기본: 설치한 채널)"}, jsonFlag},
		examples: []string{"riido update", "riido update --check"},
	},
	"project":   {name: "project", summary: "프로젝트를 만들거나 수정하고 보관·복구합니다.", usage: "riido project <create|edit|archive|restore|trash> [옵션]", subs: []subHelp{{"create", "프로젝트 생성", projectCreateUsage("project"), nil, "riido project create --workspace <ID> --title '새 프로젝트' --dry-run"}, {"edit", "프로젝트 제목·본문·일정 수정", projectEditUsage("project"), nil, "riido project edit <ID> --workspace <ID> --expected-updated-at <TIME> --title '새 제목' --dry-run"}, {"trash", "프로젝트 휴지통 이동과 목표 영구 삭제", projectRemoveUsage("project"), nil, ""}, {"archive", "프로젝트 보관", projectArchiveUsage("project", "archive"), nil, ""}, {"restore", "프로젝트 복구", projectArchiveUsage("project", "restore"), nil, ""}}},
	"milestone": {name: "milestone", summary: "목표를 만들거나 수정하고 보관·복구합니다.", usage: "riido milestone <create|edit|archive|restore|delete> [옵션]", subs: []subHelp{{"create", "목표 생성", projectCreateUsage("milestone"), nil, "riido milestone create --workspace <ID> --project-id <ID> --title '새 목표' --dry-run"}, {"edit", "목표 제목·본문·일정 수정", projectEditUsage("milestone"), nil, "riido milestone edit <ID> --workspace <ID> --expected-updated-at <TIME> --title '새 제목' --dry-run"}, {"delete", "목표 영구 삭제", projectRemoveUsage("milestone"), nil, ""}, {"archive", "목표 보관", projectArchiveUsage("milestone", "archive"), nil, ""}, {"restore", "목표 복구", projectArchiveUsage("milestone", "restore"), nil, ""}}},
	"setup": {
		name: "setup", summary: "AI 도구를 선택하거나 설치 및 로그인 상태를 확인합니다.", usage: setupUsage,
		notes: []string{
			"터미널에서 riido setup을 실행하고 목록에서 도구 번호를 선택하세요.",
			"설치 명령이 표시되면 y를 입력하고 Enter를 눌러 설치하세요.",
			"Enter만 누르면 설치를 취소합니다.",
		},
		flags:    []helpEntry{{"--check", "설치와 로그인 상태만 확인합니다. Claude Code는 --check claude를 사용하세요."}},
		examples: []string{"riido setup", "riido setup --check claude", "riido setup claude", "riido setup --check"},
	},
	"doctor": {
		name: "doctor", summary: "설치·연결 상태를 진단합니다.", usage: "riido doctor [옵션]",
		flags:    []helpEntry{{"--check-api", "로그인과 API 호출까지 확인"}, {"--usage", "최근 7일간 이 기기에서 기록한 명령 통계"}, {"--request-id <ID>", "해당 요청의 진단 정보만 확인"}, jsonFlag},
		examples: []string{"riido doctor", "riido doctor --check-api"},
	},
	"work": {
		name: "work", summary: "작업을 만들고 수정하며 댓글과 활동을 조회합니다.", usage: "riido work <명령> <RIID-1234|ID> [옵션]",
		notes: []string{keyNote},
		subs: []subHelp{
			{"get", "작업 상세를 봅니다.", "riido work get <RIID-1234|ID>", nil, "riido work get RIID-1234"},
			{"move", "작업을 프로젝트·목표에 넣거나 기존 소속에서 뺍니다.", workMoveUsage, nil, "riido work move RD-22 --workspace <ID> --team-id <ID> --milestone-id <ID> --dry-run"},
			{"convert", workConvert.summary, workConvert.usage(), nil, ""},
			{"priorities", "작업별 우선순위 점수", inspectUsage["priorities"], nil, ""},
			{"changes", "팀의 일정 변경·삭제 이력", inspectUsage["changes"], nil, ""},
			{"batch", "여러 작업의 참여자·태그·우선순위를 변경하거나 시작·완료·보관·복구합니다.", workBatchUsage, nil, "riido work batch archive --workspace <ID> --team-id <ID> --targets RD-22,RD-23 --idempotency-key archive-01 --dry-run"},
			{"receipt", "요청 키로 작업 저장 결과를 다시 확인합니다.", workReceiptUsage, nil, "riido work receipt --workspace <ID> --team-id <ID> --idempotency-key review-01"},
			{"templates", "팀의 문서 템플릿 목록을 봅니다.", workTemplatesUsage, nil, ""},
			{"template get", "선택한 템플릿의 본문을 미리 봅니다.", workTemplateGetUsage, nil, ""},
			{"create", "워크스페이스의 팀에 작업을 만듭니다.", workChangeUsage[workCommandCreate], nil, "riido work create --workspace <ID> --team-id <ID> --title '리뷰'"},
			{"update", "작업의 제목, 상태, 본문, 참여자, 태그, 우선순위, 추정치를 변경합니다.", workChangeUsage[workCommandUpdate], nil, "riido work update RD-22 --workspace <ID> --team-id <ID> --title '검토 요청'"},
			{"delete", "미리 본 휴지통 항목의 영구 삭제를 브라우저에서 승인합니다.", deletionConfirmationUsage, nil, ""},
			{"delete-preview", "영구 삭제에 포함되는 항목과 휴지통 밖 항목 수를 봅니다.", deletionPreviewUsage, pageFlags, ""},
			{"trash", "하위 작업을 포함하여 휴지통으로 옮깁니다.", workChangeUsage[workCommandTrash], nil, ""},
			{"archive", "작업을 보관합니다.", workChangeUsage[workCommandArchive], nil, "riido work archive RD-22 --workspace <ID> --team-id <ID> --dry-run"},
			{"restore", "보관한 작업을 복구합니다.", workChangeUsage[workCommandRestore], nil, "riido work restore RD-22 --workspace <ID> --team-id <ID> --dry-run"},
			{"start", "작업을 팀의 진행 상태로 전환합니다.", workChangeUsage[workCommandStart], nil, "riido work start RD-22 --workspace <ID> --team-id <ID>"},
			{"done", "작업을 팀의 완료 상태로 전환합니다.", workChangeUsage[workCommandDone], nil, "riido work done RD-22 --workspace <ID> --team-id <ID>"},
			{"list", "팀의 작업과 하위 작업을 봅니다.", "riido work list --workspace <ID> --team-id <ID>", teamWorkListHelp, "riido work list --team-id <ID>"},
			{"options", "팀·프로젝트·목표는 워크스페이스에서 조회합니다. 참여자·상태·태그·우선순위·추정 방식은 팀 ID가 필요합니다.", "riido work options <teams|projects|milestones|members|statuses|labels|priorities|estimates|task-templates> [--view full|compact] --workspace <ID> [--team-id <ID>]", pageFlags, "riido work options teams [--view full|compact] --workspace <ID>"},
			{"mine", "팀에서 내가 참여한 작업을 봅니다.", "riido work mine --workspace <ID> --team-id <ID>", teamWorkListHelp, "riido work mine --team-id <ID>"},
			{"branch", "작업의 Git 브랜치명을 출력합니다.", "riido work branch <RIID-1234|ID|URL>", nil, "riido work branch RIID-1234"},
			{"search", "제목·키·본문으로 작업을 찾습니다.", "riido work search --query <TEXT>", []helpEntry{{"--query <TEXT>", "검색어"}, {"--limit <N>", "결과 개수"}, {"--cursor <C>", "다음 페이지"}}, "riido work search --query \"로그인\""},
			{"tree", "상위·하위 작업을 봅니다.", "riido work tree <RIID-1234|ID>", nil, "riido work tree RIID-1234"},
			{"relations", "연관 작업을 보고 개인 CLI에서 연결하거나 해제합니다.", "riido work relations <RIID-1234|ID> 또는 " + workRelationChangeUsage, nil, "riido work relations add RIID-101 RIID-102 --type related-to --workspace <ID> --team-id <ID> --dry-run"},
			{"comments", "프로젝트, 목표, 작업, 하위 작업, 백로그와 대기의 댓글을 봅니다.", "riido work comments <KEY|ID> [--locator-version 2 --workspace <ID>] [--team-id <ID>] [--kind component|backlog|intake]", pageFlags, "riido work comments RIID-1234 --workspace <ID> --locator-version 2"},
			{"replies", "댓글의 답글을 봅니다.", "riido work replies <KEY|ID> --comment-id <ID> [--locator-version 2 --workspace <ID>] [--team-id <ID>] [--kind component|backlog|intake]", []helpEntry{{"--comment-id <ID>", "답글을 볼 댓글"}}, "riido work replies RIID-1234 --workspace <ID> --locator-version 2 --comment-id <COMMENT-ID>"},
			{"activity", "활동 기록을 봅니다.", "riido work activity <RIID-1234|ID>", pageFlags, "riido work activity RIID-1234"},
			{"body", "긴 본문을 나눠 읽습니다.", "riido work body <RIID-1234|ID> --version <VERSION>", []helpEntry{{"--version <VERSION>", "work get 결과의 본문 버전"}, {"--offset <N>", "읽기 시작 위치"}}, "riido work body RIID-1234 --version <VERSION>"},
		},
		flags:    []helpEntry{workspaceFlag, teamFlag, jsonFlag},
		examples: []string{"riido work get RIID-1234", "riido work search --query \"로그인\"", "riido work comments RIID-1234"},
	},
	"context": {
		name: "context", summary: "작업과 직접 연결된 맥락(작업·미팅·관계)을 한 번에 가져옵니다.", usage: "riido context get --work <RIID-1234|ID> [옵션]",
		notes: []string{keyNote, "part와 changes는 Agent 실행 전용이에요."},
		subs: []subHelp{
			{"get", "작업 맥락 묶음을 가져옵니다.", "riido context get --work <RIID-1234|ID>", nil, "riido context get --work RIID-1234"},
			{"part", "(Agent 실행 전용) 수집한 자료의 다음 부분", "riido context part <SOURCE-ID> --cursor <CURSOR>", nil, ""},
			{"changes", "(Agent 실행 전용) 이전 수집 이후 바뀐 점", "riido context changes --since <SNAPSHOT>", nil, ""},
		},
		flags:    []helpEntry{workspaceFlag, teamFlag, jsonFlag},
		examples: []string{"riido context get --work RIID-1234"},
	},
	"sprint": {
		name: "sprint", summary: "팀의 스프린트 목록과 진행 현황을 봅니다.", usage: "riido sprint <명령> [옵션]",
		subs: sprintHelp(), flags: []helpEntry{teamFlag, jsonFlag},
	},
	"backlog": {
		name: "backlog", summary: "팀의 백로그를 관리합니다.", usage: "riido backlog <명령> [옵션]",
		subs:  backlogHelp(),
		flags: []helpEntry{teamFlag, jsonFlag},
	},
	"intake": {
		name: "intake", summary: "팀 대기함에서 요청을 접수하고 검토합니다.", usage: "riido intake <명령> [옵션]",
		subs: append([]subHelp{
			{"list", "열린 요청이나 처리한 요청을 봅니다.", intakeListUsage, append([]helpEntry{{"--closed", "처리한 요청만 표시"}}, pageFlags...), "riido intake list --team-id <TEAM-ID>"},
			{"get", "요청의 제목, 상태, 기한과 추정치를 봅니다.", intakeGetUsage, []helpEntry{{"--body", "요청 본문도 표시"}}, "riido intake get <INTAKE-ID> --team-id <TEAM-ID> --body"},
		}, intakeWriteHelp()...), flags: []helpEntry{teamFlag, jsonFlag},
	},
	"inbox": {name: "inbox", summary: "내 알림과 멘션을 조회하고 읽음으로 표시합니다.", usage: "riido inbox <명령> [옵션]", subs: inboxHelp(), flags: []helpEntry{jsonFlag}},
	"document": {
		name: "document", summary: "본문을 조회·편집하고 저장된 버전으로 복원합니다.", usage: "riido document <명령> [옵션]", subs: documentHelp(), flags: []helpEntry{teamFlag, jsonFlag},
	},
	"meeting": {
		name: "meeting", summary: "팀의 미팅을 찾고 상세·본문·보드·댓글을 조회합니다.", usage: "riido meeting <명령> [옵션]",
		subs: append([]subHelp{
			{"list", "팀 미팅을 검색하거나 작업에 연결된 미팅을 봅니다.", "riido meeting list --workspace <ID> --team-id <ID> [--query <검색어>] [--from DATE|RFC3339] [--until DATE|RFC3339] [--calendar] [--view full|compact] [--page <N>] [--limit <N>]", []helpEntry{workFlag, {"--from YYYY-MM-DD", "조회 시작일(UTC)."}, {"--until YYYY-MM-DD", "조회 종료일(UTC, 당일 포함)."}, {"--page <N>", "1부터 시작하는 페이지 번호."}, {"--limit <N>", "페이지당 미팅 수(1~100)."}}, "riido meeting list --workspace <ID> --team-id <ID> --query 스탠드업"},
			{"from-template", "템플릿으로 미팅 한 건을 만듭니다.", meetingOnceUsage, []helpEntry{teamFlag, jsonFlag}, meetingOnceUsage},
			{"repeat", "팀 미팅 템플릿의 반복 일정을 설정합니다.", meetingRepeatUsage, []helpEntry{teamFlag, jsonFlag}, meetingRepeatUsage},
			{"templates", "미팅 템플릿을 찾고 반복 일정과 시간대를 확인합니다.", meetingTemplatesUsage, []helpEntry{teamFlag, jsonFlag}, "riido meeting templates --workspace <ID> --team-id <ID>"},
			{"cards", "미팅 안건과 수정 버전을 조회합니다.", meetingCardsUsage, []helpEntry{teamFlag, jsonFlag}, "riido meeting cards <MEETING-ID> --workspace <ID> --team-id <ID>"},
			{"links", "미팅에 저장된 링크 목록을 조회합니다.", meetingLinksUsage, []helpEntry{teamFlag, jsonFlag}, "riido meeting links <MEETING-ID> --workspace <ID> --team-id <ID>"},
			{"delete", "대상과 수정 시각을 확인하고 일반 미팅을 휴지통으로 옮깁니다.", meetingDeleteUsage, []helpEntry{{"--confirm", "확인한 미팅을 휴지통으로 옮깁니다."}}, "riido meeting delete <ID> --workspace <ID> --team-id <ID> --dry-run"},
			{"get", "미팅 상세·본문·보드를 봅니다.", "riido meeting get <MEETING-ID> --team-id <ID>", []helpEntry{{"--limit <N>", "보드 카드 개수 (기본 100, 최대 200)"}, {"--cursor <C>", "다음 보드 페이지"}}, "riido meeting get <MEETING-ID> --team-id <TEAM-ID>"},
			{"comments", "미팅 댓글과 지정한 댓글의 답글을 봅니다.", "riido meeting comments <MEETING-ID> --team-id <ID> [--comment-id <PARENT-ID>]", pageFlags, "riido meeting comments <MEETING-ID> --team-id <TEAM-ID> --comment-id <PARENT-ID>"},
			{"body", "긴 본문을 나눠 읽습니다.", "riido meeting body <MEETING-ID> --team-id <ID> --version <VERSION>", []helpEntry{{"--version <VERSION>", "meeting get 결과의 본문 버전"}}, ""},
		}, meetingHelpCommands()...),
		flags:    []helpEntry{workspaceFlag, teamFlag, jsonFlag},
		examples: []string{"riido meeting list --work RIID-1234"},
	},
	"agents": {
		name: "agents", summary: "작업의 에이전트를 조회하고 내 실행을 제어합니다.", usage: "riido agents <명령> --work <RIID-1234|ID> [옵션]",
		notes: []string{"연결 상태는 멘션·실행 허가를 뜻하지 않아요."},
		subs: []subHelp{
			{"list", "Agent 목록을 봅니다.", "riido agents list --work <RIID-1234|ID>", []helpEntry{{"--cursor <C>", "다음 페이지"}}, "riido agents list --work RIID-1234"},
			{"start", "작업의 에이전트를 시작합니다.", "riido agents start <AGENT-ID> --work <RIID-1234|ID> --workspace <ID> --team-id <ID> --message <TEXT> --idempotency-key <KEY> (--dry-run|--confirm)", nil, ""},
			{"send", "내 실행에 후속 메시지를 보냅니다.", "riido agents send <AGENT-ID> --work <RIID-1234|ID> --workspace <ID> --team-id <ID> --thread-id <ID> --assignment-id <ID> --run-id <ID> --message <TEXT> --idempotency-key <KEY> (--dry-run|--confirm)", nil, ""},
			{"stop", "지정한 내 실행을 중지합니다.", "riido agents stop <AGENT-ID> --work <RIID-1234|ID> --workspace <ID> --team-id <ID> --thread-id <ID> --assignment-id <ID> --run-id <ID> --idempotency-key <KEY> (--dry-run|--confirm)", nil, ""},
			{"show", "Agent 상세를 봅니다.", "riido agents show <AGENT-ID> --work <RIID-1234|ID>", nil, "riido agents show <AGENT-ID> --work RIID-1234"},
		},
		flags:    []helpEntry{workFlag, workspaceFlag, teamFlag, jsonFlag},
		examples: []string{"riido agents list --work RIID-1234"},
	},
	"thread": {
		name: "thread", summary: "작업의 Agent 대화를 조회합니다.", usage: "riido thread <명령> --work <RIID-1234|ID> [옵션]",
		subs: []subHelp{
			{"list", "대화 목록을 봅니다.", "riido thread list --work <RIID-1234|ID>", nil, "riido thread list --work RIID-1234"},
			{"show", "대화 내용을 봅니다.", "riido thread show <THREAD-ID> --work <RIID-1234|ID>", nil, "riido thread show <THREAD-ID> --work RIID-1234"},
		},
		flags:    []helpEntry{workFlag, workspaceFlag, teamFlag, jsonFlag},
		examples: []string{"riido thread list --work RIID-1234"},
	},
	"job": {
		name: "job", summary: "대기열 작업의 반영 상태를 확인하거나 취소합니다.", usage: jobUsage,
		subs: []subHelp{{"status", "현재 상태를 조회합니다.", "riido job status <JOB-ID>", nil, "riido job status <JOB-ID>"}, {"wait", "최종 상태까지 기다립니다.", "riido job wait <JOB-ID> [--timeout 5m]", nil, "riido job wait <JOB-ID> --timeout 5m"}, {"cancel", "반영을 시작하기 전 작업을 취소합니다.", "riido job cancel <JOB-ID> [--dry-run]", nil, "riido job cancel <JOB-ID> --dry-run"}},
	},
	"run": {name: "run", summary: "실행 단계와 출처별 요약을 기록합니다.", usage: runRecordUsage, subs: []subHelp{{"step", "단계 시작이나 완료를 기록합니다.", runRecordUsage, nil, "riido run step start '자료 검토' --help"}, {"brief", "출처별 결정과 추정 요약을 읽거나 기록합니다.", runRecordUsage, nil, "riido run brief get --help"}}},
	"session": {
		name: "session", summary: "외부 세션의 Riido 스레드 사용을 시작하고 종료합니다.", usage: sessionUsage,
		subs: []subHelp{{"push", "외부 세션 요약을 스레드에 전송합니다.", sessionUsage, nil, "riido session push --work RIID-1234 --workspace <ID> --thread-id <ID> --lease-id <ID> --summary 요약 --wait"}, {"link", "스레드에 연결하고 lease ID를 받습니다.", sessionUsage, nil, "riido session link --work RIID-1234 --workspace <ID> --thread-id <ID>"}, {"heartbeat", "연결한 세션의 사용 시간을 연장합니다.", sessionUsage, nil, "riido session heartbeat --work RIID-1234 --workspace <ID> --thread-id <ID> --lease-id <ID>"}, {"release", "사용을 마친 세션을 명시적으로 해제합니다.", sessionUsage, nil, "riido session release --work RIID-1234 --workspace <ID> --thread-id <ID> --lease-id <ID>"}},
	},
	"comment": {
		name: "comment", summary: "작업에 현재 계정의 댓글을 작성합니다.", usage: commentUsage,
		subs: []subHelp{
			{"add", "작업에 댓글을 작성합니다.", commentAddUsage, nil, "riido comment add --work RIID-1234 --workspace <ID> --body '자료를 확인했습니다.' --idempotency-key review-1"},
			{"reply", "작업 댓글에 답글을 작성합니다.", commentReplyUsage, nil, ""},
			{"react", "작업 댓글이나 답글에 내 계정으로 이모지를 추가합니다.", commentReactUsage, nil, ""},
			{"update", "내 댓글이나 답글을 수정합니다.", commentUpdateUsage, nil, ""},
			{"delete", "내 댓글이나 답글을 삭제합니다.", commentDeleteUsage, nil, ""},
		},
		flags: []helpEntry{workFlag, workspaceFlag, teamFlag, jsonFlag, {"--body <TEXT>", "댓글에 담을 일반 텍스트"}, {"--idempotency-key <KEY>", "재시도할 때 그대로 사용할 키"}, {"--dry-run", "계정과 대상 작업을 확인하고 미리 봅니다."}},
	},
	"resource": {
		name: "resource", summary: "작업의 자료를 조회하고 첨부 파일을 저장합니다.", usage: "riido resource <명령> [옵션]",
		subs:     []subHelp{{"add-link", "작업에 참고 링크를 추가합니다.", resourceAddLinkUsage, nil, "riido resource add-link --help"}, {"remove-link", "작업에서 참고 링크를 제거합니다.", resourceRemoveLinkUsage, nil, "riido resource remove-link --help"}, {"upload", "로컬 파일을 작업에 첨부합니다.", resourceUploadUsage, nil, "riido resource upload --help"}, {"delete", "첨부 파일 한 개를 확인하고 브라우저에서 삭제를 승인합니다.", resourceDeleteUsage, nil, resourceDeleteUsage}, {"download", "선택한 첨부 한 개를 파일로 저장합니다.", resourceDownloadUsage, nil, resourceDownloadUsage}, {"list", "연결된 자료 목록을 봅니다.", "riido resource list --work <RIID-1234|ID>", nil, "riido resource list --work RIID-1234"}},
		flags:    []helpEntry{workFlag, workspaceFlag, teamFlag, jsonFlag},
		examples: []string{"riido resource list --work RIID-1234"},
	},
	"repo": {
		name: "repo", summary: "작업에 연결된 저장소·PR을 봅니다.", usage: "riido repo list --work <RIID-1234|ID> [옵션]",
		subs:     []subHelp{{"list", "연결된 저장소·PR 목록을 봅니다.", "riido repo list --work <RIID-1234|ID>", nil, "riido repo list --work RIID-1234"}},
		flags:    []helpEntry{workFlag, workspaceFlag, teamFlag, jsonFlag},
		examples: []string{"riido repo list --work RIID-1234"},
	},
	"workspace": {
		name: "workspace", summary: "참여 중인 워크스페이스를 보고 기본값을 정합니다.", usage: "riido workspace <명령> [옵션]",
		subs: []subHelp{
			{"list", "참여 중인 워크스페이스를 봅니다.", "riido workspace list [--view full|compact]", []helpEntry{{"--limit <N>", "한 번에 볼 개수 (기본 50, 최대 100)"}, {"--cursor <C>", "다음 페이지"}}, "riido workspace list"},
			{"dashboard", "관리자가 팀 현황과 작업 목록을 조회합니다.", dashboardUsage, []helpEntry{{"--from <날짜>", "조회 시작일 (UTC)"}, {"--through <날짜>", "마지막 날짜 포함 (UTC)"}, {"--page <번호>", "조회할 페이지"}, {"--limit <건수>", "페이지당 1~100건"}}, "riido workspace dashboard --workspace <ID> --team-id <ID> --from 2026-12-01"},
			{"billing", "관리자가 구독과 청구 금액을 확인하고 변경 화면을 엽니다.", billingUsage, []helpEntry{{"--open <plans|billing>", "요금제 또는 청구 설정 열기"}}, "riido workspace billing --workspace <ID>"},
			{"integration", "연결 상태를 확인하고 서비스의 연결·설정·해제 화면을 엽니다.", integrationUsage, []helpEntry{{"--open", "브라우저에서 해당 서비스 설정 열기"}}, "riido workspace integration github --workspace <ID> --open"},
			{"admin-change", "조직 변경을 요청하고 브라우저에서 한 건씩 승인합니다.", orgChangeUsage, nil, "riido workspace admin-change team-rename --workspace <ID> --team-id <ID> --name QA"},
			{"admin-status", "조직 변경 요청의 처리 결과를 확인합니다.", orgStatusUsage, nil, "riido workspace admin-status --request-id <ID>"},
			{"admin-access", "현재 계정의 워크스페이스 또는 팀 관리자 권한을 확인합니다.", adminAccessUsage, nil, "riido workspace admin-access --workspace <ID>"},
			{"use", "기본 워크스페이스로 저장합니다. 지금 멤버인지 확인한 뒤 저장해요.", "riido workspace use <WORKSPACE-ID>", nil, "riido workspace use <WORKSPACE-ID>"},
		},
		flags:    []helpEntry{{"--profile <NAME>", "저장할 프로필"}, jsonFlag},
		examples: []string{"riido workspace list [--view full|compact]", "riido workspace use <WORKSPACE-ID>"},
	},
	"config": {
		name: "config", summary: "이 기기의 CLI 기본 설정을 보고 바꿉니다.", usage: "riido config <명령> [옵션]",
		notes: []string{"키: profile, api_origin, auth_origin, workspace, team, format, timeout · 빈 값을 넣으면 설정이 지워져요. 비밀값은 저장하지 않아요."},
		subs: []subHelp{
			{"link", "저장소의 기본 팀과 프로젝트를 연결합니다.", "riido config link --workspace <ID> --team-id <ID> [--project-id <ID>]", nil, ""},
			{"target", "저장소에 연결된 대상을 확인합니다.", "riido config target [--verify]", nil, "riido config target"},
			{"unlink", "저장소의 연결을 해제합니다.", "riido config unlink", nil, ""},
			{"list", "현재 설정과 출처를 봅니다.", "riido config list", nil, "riido config list"},
			{"get", "설정 하나를 봅니다.", "riido config get <KEY>", nil, "riido config get workspace"},
			{"set", "설정을 저장합니다.", "riido config set <KEY> <VALUE>", nil, "riido config set profile staging"},
		},
		flags:    []helpEntry{{"--profile <NAME>", "대상 프로필 (local | staging | production)"}, jsonFlag},
		examples: []string{"riido config list", "riido config set profile staging"},
	},
	"completion": {
		name: "completion", summary: "셸 자동완성 스크립트를 출력합니다.", usage: "riido completion <bash|zsh|fish|powershell>",
		notes:    []string{"출력을 파일로 저장한 뒤 셸 설정에서 불러오세요 (zsh는 compinit 다음). 설정 파일을 자동으로 바꾸지 않아요."},
		examples: []string{"riido completion zsh > ~/.riido/completion.zsh", "echo 'source ~/.riido/completion.zsh' >> ~/.zshrc"},
	},
	"capabilities": {
		name: "capabilities", summary: "이 CLI가 지원하는 명령을 보여줍니다.", usage: "riido capabilities [옵션]",
		flags: []helpEntry{jsonFlag}, examples: []string{"riido capabilities"},
	},
	"version": {
		name: "version", summary: "CLI 버전을 보여줍니다.", usage: "riido version",
		examples: []string{"riido version"},
	},
}

var teamWorkListHelp = []helpEntry{{"--status-id <ID>", "상태 필터"}, {"--member-id <ID>", "참여자 필터"}, {"--label-id <ID>", "태그 필터"}, {"--limit <N>", "페이지 크기 (1~100)"}, {"--cursor <C>", "다음 페이지"}}
