package contextcli

// CommandStatus says whether a command works in this binary today.
type CommandStatus string

const (
	CommandAvailable   CommandStatus = "available"
	CommandNeedsDaemon CommandStatus = "needs_daemon_support"
	CommandUnavailable CommandStatus = "unavailable"
)

// CommandCapability describes one command and the modes it serves.
type CommandCapability struct {
	Name   string        `json:"name"`
	Modes  []Mode        `json:"modes"`
	Status CommandStatus `json:"status"`
	Note   string        `json:"note,omitempty"`
}

// CapabilitiesData is the data payload of `riido capabilities`.
type CapabilitiesData struct {
	CLIVersion            string              `json:"cli_version"`
	EnvelopeSchemaVersion string              `json:"envelope_schema_version"`
	ContextIPCMethod      string              `json:"context_ipc_method"`
	ContextIPCSchema      string              `json:"context_ipc_schema_version"`
	Commands              []CommandCapability `json:"commands"`
}

const (
	noteDaemonBroker = "agent mode: daemon의 context_read 브로커(RIIDO_CONTEXT_CLI=on)가 필요하고, Riido 데이터 조회는 control-plane 실행 grant 이후 가능합니다"
	noteUserMode     = "user mode: 서명된 OS 인증 보호 도우미와 OAuth 로그인이 필요합니다; 앱 로그인과 daemon은 사용하지 않습니다"
	noteUnsupported  = "아직 구현되지 않은 명령입니다. 실행하면 원격 조회 없이 exit 8을 반환합니다"
)

// ReadCommandUnavailable guards the agent broker; user-only reads dispatch separately.
func ReadCommandUnavailable(name string) bool {
	switch name {
	case "work search":
		return true
	default:
		return false
	}
}

// Capabilities returns the static capability table for cliVersion.
func Capabilities(cliVersion string) CapabilitiesData {
	agentRead := func(name string) CommandCapability {
		if name == "context changes" {
			return CommandCapability{Name: name, Modes: []Mode{ModeAgent}, Status: CommandNeedsDaemon, Note: noteDaemonBroker + "; --since SNAPSHOT으로 같은 대화의 캡처를 비교합니다; 서버 changes API 필요, 사용자 mode/캐시/자동 delta는 미지원"}
		}
		if name == "work search" {
			return CommandCapability{Name: name, Modes: []Mode{ModeUser}, Status: CommandAvailable, Note: noteUserMode + "; --workspace ID와 --query, --cursor/--limit으로 현재 권한의 제목·키·본문을 검색합니다; 새 서버 검색 API 배포가 필요하며 agent mode는 exit 8입니다"}
		}
		if name == "work activity" {
			return CommandCapability{Name: name, Modes: []Mode{ModeAgent, ModeUser}, Status: CommandAvailable, Note: noteDaemonBroker + "; " + noteUserMode + "; --page/--limit으로 현재 권한의 활동을 조회합니다; agent는 원 작업과 대상의 현재 권한을 서버에서 검사하며 새 explicit-read API 배포가 필요합니다"}
		}
		if name == "agents list" || name == "agents show" || name == "whoami" || name == "work get" || name == "work tree" || name == "work comments" || name == "work relations" || name == "context get" || name == "meeting get" || name == "meeting list" {
			note := noteDaemonBroker + "; " + noteUserMode
			if name == "agents list" || name == "agents show" {
				note += "; user mode는 --work ID와 --workspace ID로 현재 공개 Agent를 조회합니다; 목록은 50개/--cursor, 멘션·실행 허가 판정 없음; 전용 monolith/CP reader 활성화 필요"
			}
			if name == "work get" {
				note += "; user mode는 작업 ID와 --team-id만 지원합니다"
			}
			if name == "work comments" {
				note += "; 개인 모드에서 --locator-version 2와 --workspace로 프로젝트와 목표를 조회합니다. 작업과 하위 작업은 --team-id, 백로그와 대기는 --kind backlog 또는 --kind intake를 함께 사용합니다. --page/--limit으로 조회하고 --kind 선택 시 source version으로 이어 읽습니다; agent mode의 구형 스냅샷은 고정 20개 --cursor, 새 맥락은 parts의 context part 명령으로 이어 읽습니다; 명시적 추가 조회는 현재 권한으로 --page/--limit/--version을 사용합니다"
			}
			if name == "context get" {
				note += "; agent mode는 data.snapshot_id/captured_at으로 서버 스냅샷을 식별합니다; 새로 조회한 자료 시각이나 권한을 뜻하지 않으며 changes 비교에는 새 서버 API가 필요합니다"
				note += "; user mode는 --work ID와 --team-id로 직접 연결된 맥락을 조회하며 서버 read-scope 계약 배포가 필요합니다"
			}
			if name == "meeting get" {
				note += "; user mode는 미팅 ID와 --team-id, --cursor/--limit으로 보드를 이어 읽으며 서버 read-scope 계약 배포가 필요합니다"
			}
			if name == "meeting list" {
				note += "; 개인 모드는 팀과 워크스페이스를 지정해 검색어·날짜·페이지로 미팅 목록을 조회합니다. --work로 직접 연결된 미팅을 최대 5개 조회할 수 있습니다"
			}
			if name == "work tree" {
				note += "; user mode는 작업 ID와 --team-id로 프로젝트·목표·상위 작업과 하위 최대 10개를 한 단계 조회합니다; 서버 read-scope 계약 배포가 필요합니다"
			}
			if name == "work relations" {
				note += "; user mode는 작업 ID와 --team-id로 직접 관계를 실시간 조회하며 페이지 옵션은 없습니다; agent mode는 기존 snapshot을 사용합니다; 서버 관계 조회 권한 배포가 필요합니다"
			}
			return CommandCapability{Name: name, Modes: []Mode{ModeAgent, ModeUser}, Status: CommandAvailable, Note: note}
		}
		if ReadCommandUnavailable(name) {
			return CommandCapability{Name: name, Modes: []Mode{ModeAgent}, Status: CommandUnavailable, Note: noteUnsupported}
		}
		return CommandCapability{Name: name, Modes: []Mode{ModeAgent}, Status: CommandNeedsDaemon, Note: noteDaemonBroker}
	}
	local := func(name string) CommandCapability {
		return CommandCapability{Name: name, Modes: []Mode{ModeAgent, ModeUser}, Status: CommandAvailable}
	}
	userOnly := func(name, note string) CommandCapability {
		return CommandCapability{Name: name, Modes: []Mode{ModeUser}, Status: CommandAvailable, Note: note}
	}
	commands := []CommandCapability{
		userOnly("auth link", "이 기기의 CLI와 Riido 앱을 연결합니다."),
		userOnly("auth repair", "브라우저에서 다시 동의하고 보호 저장소를 복구합니다."),
		userOnly("auth transfer", "연결을 현재 기기로 옮기거나 중단된 전환을 복구합니다."),
		userOnly("work receipt", "요청 키로 작업 저장 결과를 확인합니다."),
		userOnly("work move", "작업을 프로젝트·목표에 넣거나 기존 소속에서 뺍니다."),
		userOnly("work priorities", "작업·프로젝트·목표의 우선순위 점수를 조회합니다."),
		userOnly("work trash", "작업과 하위 작업을 휴지통으로 이동합니다."),
		userOnly("project trash", "프로젝트 휴지통 이동과 목표 영구 삭제"),
		userOnly("milestone delete", "목표 영구 삭제"),
		userOnly("work convert", "작업을 백로그 또는 대기로 전환합니다."),
		userOnly("intake review-unlink", "대기 검토 연결을 해제합니다."),
		userOnly("work options project-teams", "프로젝트 참여 팀 후보를 조회합니다."),
		userOnly("work changes", "팀의 일정 변경과 삭제 이력을 조회합니다."),
		userOnly("backlog get", "백로그 한 건을 조회합니다."),
		userOnly("work batch", "같은 팀 작업 최대 25건의 상태·보관 여부 또는 참여자·라벨·우선순위를 미리 확인하고 변경합니다. 일부만 처리되면 종료 코드 9와 항목별 저장 결과를 확인하세요."),
		userOnly("meeting cards", "미팅 안건과 수정 버전을 조회합니다."),
		userOnly("meeting links", "미팅에 저장된 링크를 조회합니다."),
		userOnly("meeting create", "팀 미팅을 만듭니다."),
		userOnly("meeting edit", "미팅 제목, 일정, 장소와 설명을 수정합니다."),
		userOnly("meeting card-add", "미팅 보드에 안건을 추가합니다."),
		userOnly("meeting card-edit", "미팅 안건의 내용을 수정합니다."),
		userOnly("meeting work-link", "같은 팀의 기존 작업을 미팅에 연결합니다."),
		userOnly("meeting work-unlink", "미팅에서 기존 작업의 연결을 해제합니다."),
		userOnly("meeting link-add", "미팅에 링크를 추가합니다."),
		userOnly("meeting link-edit", "미팅 링크의 주소·제목·설명을 수정합니다."),
		userOnly("meeting link-delete", "미팅에서 링크를 삭제합니다."),
		userOnly("meeting card-delete", "미팅 보드에서 항목을 삭제합니다."),
		userOnly("meeting card-convert", "보드 항목을 같은 팀의 작업으로 전환합니다."),
		userOnly("work templates", "팀의 문서 템플릿 목록을 조회합니다."),
		userOnly("work template get", "ID로 팀 문서 템플릿 본문을 조회합니다."),
		userOnly("meeting templates", "팀 미팅 템플릿과 반복 일정을 조회합니다."),
		userOnly("meeting from-template", "템플릿으로 미팅 한 건을 만듭니다."),
		userOnly("meeting repeat", "템플릿의 반복 일정을 설정합니다."),
		userOnly("document get", "본문과 현재 버전을 조회합니다."),
		userOnly("document edit", "미팅, 백로그, 검토 전 대기 항목의 본문을 편집합니다."),
		userOnly("document history", "저장된 본문 이력을 조회합니다."),
		userOnly("document version", "특정 버전의 본문을 확인합니다."),
		userOnly("document restore", "선택한 버전을 새 이력으로 복원합니다."),
		userOnly("resource add-link", "작업에 참고 링크를 추가합니다."),
		userOnly("resource remove-link", "작업에서 참고 링크를 제거합니다."),
		userOnly("resource upload", "작업에 로컬 파일을 첨부합니다."),
		userOnly("resource download", "작업에 첨부된 파일을 저장합니다."),
		userOnly("resource delete", "첨부 파일 한 건의 삭제를 브라우저에서 승인합니다."),
		userOnly("inbox list", "받은 알림을 조회합니다."),
		userOnly("inbox mentions", "나를 멘션한 알림을 조회합니다."),
		userOnly("inbox read", "내 알림 한 건을 읽음으로 표시합니다."),
		userOnly("inbox subscription", "현재 구독 상태를 확인합니다."),
		userOnly("inbox subscribe", "대상의 알림을 구독합니다."),
		userOnly("inbox unsubscribe", "대상 알림의 구독을 해제합니다."),
		userOnly("workspace admin-access", "조직에서 수행할 수 있는 관리 작업을 확인합니다."),
		userOnly("workspace admin-change", "조직 변경을 요청하고 브라우저에서 한 건씩 확인합니다."),
		userOnly("workspace admin-status", "조직 변경 요청의 승인 결과를 확인합니다."),
		userOnly("workspace integration", "외부 서비스의 연결 상태와 관리 화면을 확인합니다."),
		userOnly("workspace billing", "관리자가 구독과 청구 금액을 조회하고 결제 관리 화면을 엽니다."),
		userOnly("workspace dashboard", "관리자가 팀 현황과 작업 목록을 조회합니다."),
		userOnly("agents start", "실행 권한을 승인한 작업에서 에이전트를 시작합니다."),
		userOnly("agents send", "본인이 시작한 실행에 후속 메시지를 보냅니다."),
		userOnly("agents stop", "본인이 시작한 실행을 확인하고 중지합니다."),
		{Name: "completion", Modes: []Mode{ModeAgent, ModeUser}, Status: CommandAvailable, Note: "bash/zsh/fish/PowerShell 사용자 터미널용 정적 자동완성 스크립트; 자격·설정·API 접근 없음"},
		userOnly("config link", "현재 폴더의 작업 범위를 지정합니다."),
		userOnly("config target", "현재 폴더의 작업 범위를 확인합니다."),
		userOnly("config unlink", "현재 폴더의 작업 범위 설정을 해제합니다."),
		{Name: "config list", Modes: []Mode{ModeUser}, Status: CommandAvailable, Note: "비밀값 없는 프로필 설정·환경변수와 출처를 표시합니다"},
		{Name: "config get", Modes: []Mode{ModeUser}, Status: CommandAvailable, Note: "프로필 설정·환경변수에서 한 값을 표시합니다"},
		{Name: "config set", Modes: []Mode{ModeUser}, Status: CommandAvailable, Note: "local/staging/production 프로필의 비밀값 없는 설정; 자격·권한은 저장하지 않습니다"},
		{Name: "workspace use", Modes: []Mode{ModeUser}, Status: CommandAvailable, Note: noteUserMode + "; 현재 멤버십과 로그인 세션 확인 후 프로필 기본 워크스페이스를 저장합니다; 권한을 부여하지 않습니다"},
		{Name: "workspace list", Modes: []Mode{ModeUser}, Status: CommandAvailable, Note: noteUserMode + "; 현재 활성 멤버인 워크스페이스 ID·이름·demo만 조회합니다; 기본 50/최대 100, --cursor로 같은 limit 이어 읽기; getCLIWorkspaces 배포 필요"},
		{Name: "thread list", Modes: []Mode{ModeAgent, ModeUser}, Status: CommandAvailable, Note: noteUserMode + "; 작업·워크스페이스 ID로 현재 서버 보관 대화 요약을 조회합니다; 별도 monolith ticket/CP authorizer 활성화 필요, 전체 과거 기록 보장 없음; agent mode는 실행 lease와 현재 작업 권한으로 조회하며 explicit-read API 배포가 필요합니다"},
		{Name: "thread show", Modes: []Mode{ModeAgent, ModeUser}, Status: CommandAvailable, Note: noteUserMode + "; 대화 ID와 작업·워크스페이스 ID로 현재 서버 보관 메시지를 조회합니다; 매번 같은 권한을 재확인하며 16 MiB 이내 보관분을 사용자 모드에서 --limit과 --cursor로 이어 읽기; agent mode는 현재 실행 요청자의 권한으로 조회합니다"},
		{Name: "repo list", Modes: []Mode{ModeUser}, Status: CommandAvailable, Note: noteUserMode + "; --work ID와 --team-id로 저장된 저장소·PR 메타데이터를 조회합니다; 로컬 Git/GitHub/SSH 인증은 사용·확인하지 않습니다; 큰 메타데이터 자동 이어 읽기 한도 16 MiB, 초과 시 work body 사용; agent mode는 exit 8입니다"},
		{Name: "resource list", Modes: []Mode{ModeUser}, Status: CommandAvailable, Note: noteUserMode + "; --work ID와 --team-id로 링크·첨부·Figma 참조를 조회합니다; 큰 메타데이터 자동 이어 읽기 한도 16 MiB, 초과 시 work body 사용; agent mode는 exit 8입니다"},
		{Name: "session link", Modes: []Mode{ModeUser}, Status: CommandAvailable, Note: "작업 스레드에 외부 세션을 연결하고 lease ID를 발급받습니다."},
		{Name: "session heartbeat", Modes: []Mode{ModeUser}, Status: CommandAvailable, Note: "현재 소유한 외부 세션의 lease를 연장합니다."},
		{Name: "session release", Modes: []Mode{ModeUser}, Status: CommandAvailable, Note: "기존 lease를 해제하고 해당 세션을 다시 사용할 수 있게 합니다."},
		{Name: "session push", Modes: []Mode{ModeUser}, Status: CommandAvailable, Note: "요약을 작업 스레드 반영 대기열에 접수하고 job ID를 받습니다. 같은 키로 재시도할 수 있습니다."},
		{Name: "job status", Modes: []Mode{ModeUser}, Status: CommandAvailable, Note: "현재 계정의 대기열 작업 상태와 반영 결과를 조회합니다."},
		{Name: "job wait", Modes: []Mode{ModeUser}, Status: CommandAvailable, Note: "대기열 작업의 최종 상태를 기다립니다. 시간 초과 후 같은 ID로 다시 조회할 수 있습니다."},
		{Name: "job cancel", Modes: []Mode{ModeUser}, Status: CommandAvailable, Note: "별도 브라우저 승인으로 아직 반영을 시작하지 않은 대기열 작업을 취소합니다."},
		{Name: "comment add", Modes: []Mode{ModeUser}, Status: CommandAvailable, Note: "워크스페이스의 댓글 작성 승인을 재사용합니다. 같은 키와 본문으로 재시도하세요."},
		{Name: "comment reply", Modes: []Mode{ModeUser}, Status: CommandAvailable, Note: "작업의 댓글에 답글을 작성합니다."},
		{Name: "comment update", Modes: []Mode{ModeUser}, Status: CommandAvailable, Note: "워크스페이스의 댓글 관리 권한으로 내 댓글과 답글을 수정합니다."},
		{Name: "comment react", Modes: []Mode{ModeUser}, Status: CommandAvailable, Note: "워크스페이스별 댓글 반응 권한으로 작업 댓글과 답글에 이모지를 남깁니다."},
		{Name: "comment delete", Modes: []Mode{ModeUser}, Status: CommandAvailable, Note: "워크스페이스의 댓글 관리 권한으로 내 댓글과 답글을 삭제합니다."},
		{Name: "work archive", Modes: []Mode{ModeUser}, Status: CommandAvailable, Note: "작업을 보관합니다."},
		{Name: "work restore", Modes: []Mode{ModeUser}, Status: CommandAvailable, Note: "보관된 작업을 복구합니다."},
		{Name: "run brief get", Modes: []Mode{ModeUser}, Status: CommandAvailable, Note: "작업·스레드 권한과 출처를 확인합니다. 기록을 변경할 때 설치 인증 도우미와 별도 브라우저 승인이 필요합니다."},
		{Name: "run brief put", Modes: []Mode{ModeUser}, Status: CommandAvailable, Note: "작업·스레드 권한과 출처를 확인합니다. 기록을 변경할 때 설치 인증 도우미와 별도 브라우저 승인이 필요합니다."},
		{Name: "run step start", Modes: []Mode{ModeUser}, Status: CommandAvailable, Note: "작업·스레드 권한과 출처를 확인합니다. 기록을 변경할 때 설치 인증 도우미와 별도 브라우저 승인이 필요합니다."},
		{Name: "run step done", Modes: []Mode{ModeUser}, Status: CommandAvailable, Note: "작업·스레드 권한과 출처를 확인합니다. 기록을 변경할 때 설치 인증 도우미와 별도 브라우저 승인이 필요합니다."},
		{Name: "backlog list", Modes: []Mode{ModeUser}, Status: CommandAvailable, Note: "선택한 섹션의 백로그를 조회합니다."},
		{Name: "backlog convert", Modes: []Mode{ModeUser}, Status: CommandAvailable, Note: "백로그를 작업으로 전환합니다."},
		{Name: "backlog create", Modes: []Mode{ModeUser}, Status: CommandAvailable, Note: "백로그를 만듭니다."},
		{Name: "backlog update", Modes: []Mode{ModeUser}, Status: CommandAvailable, Note: "제목이나 섹션을 변경합니다."},
		{Name: "backlog cancel", Modes: []Mode{ModeUser}, Status: CommandAvailable, Note: "항목을 취소합니다."},
		{Name: "backlog restore", Modes: []Mode{ModeUser}, Status: CommandAvailable, Note: "취소한 항목을 복구합니다."},
		{Name: "backlog delete", Modes: []Mode{ModeUser}, Status: CommandAvailable, Note: "항목을 휴지통으로 옮깁니다."},
		{Name: "backlog section-create", Modes: []Mode{ModeUser}, Status: CommandAvailable, Note: "섹션을 만듭니다."},
		{Name: "backlog section-rename", Modes: []Mode{ModeUser}, Status: CommandAvailable, Note: "섹션 이름을 바꿉니다."},
		{Name: "backlog section-move", Modes: []Mode{ModeUser}, Status: CommandAvailable, Note: "섹션 순서를 바꿉니다."},
		{Name: "backlog section-delete", Modes: []Mode{ModeUser}, Status: CommandAvailable, Note: "섹션과 선택한 항목을 정리합니다."},
		{Name: "sprint list", Modes: []Mode{ModeUser}, Status: CommandAvailable, Note: "스프린트 목록을 봅니다."},
		{Name: "sprint create", Modes: []Mode{ModeUser}, Status: CommandAvailable, Note: "팀의 다음 스프린트를 만듭니다."},
		{Name: "sprint update", Modes: []Mode{ModeUser}, Status: CommandAvailable, Note: "제목과 설명을 변경합니다."},
		{Name: "sprint delete", Modes: []Mode{ModeUser}, Status: CommandAvailable, Note: "예정된 스프린트를 삭제합니다."},
		{Name: "sprint add-work", Modes: []Mode{ModeUser}, Status: CommandAvailable, Note: "작업을 편입합니다."},
		{Name: "sprint remove-work", Modes: []Mode{ModeUser}, Status: CommandAvailable, Note: "작업을 제외합니다."},
		{Name: "sprint current", Modes: []Mode{ModeUser}, Status: CommandAvailable, Note: "현재 스프린트를 봅니다."},
		{Name: "sprint get", Modes: []Mode{ModeUser}, Status: CommandAvailable, Note: "스프린트 상세를 봅니다."},
		{Name: "backlog sections", Modes: []Mode{ModeUser}, Status: CommandAvailable, Note: "팀의 활성 백로그 섹션을 순서대로 봅니다."},
		{Name: "intake list", Modes: []Mode{ModeUser}, Status: CommandAvailable, Note: "현재 팀의 대기함을 페이지 단위로 조회합니다."},
		{Name: "intake get", Modes: []Mode{ModeUser}, Status: CommandAvailable, Note: "팀에서 볼 수 있는 대기 요청의 상세를 조회합니다."},
		{Name: "intake create", Modes: []Mode{ModeUser}, Status: CommandAvailable, Note: "새 요청을 접수합니다."},
		{Name: "intake update", Modes: []Mode{ModeUser}, Status: CommandAvailable, Note: "열린 요청의 제목과 속성을 수정합니다."},
		{Name: "intake approve", Modes: []Mode{ModeUser}, Status: CommandAvailable, Note: "작업이나 백로그로 승인합니다."},
		{Name: "intake reject", Modes: []Mode{ModeUser}, Status: CommandAvailable, Note: "요청을 거절합니다."},
		{Name: "intake cancel", Modes: []Mode{ModeUser}, Status: CommandAvailable, Note: "요청을 취소합니다."},
		{Name: "intake restore", Modes: []Mode{ModeUser}, Status: CommandAvailable, Note: "처리한 요청을 다시 엽니다."},
		{Name: "intake delete", Modes: []Mode{ModeUser}, Status: CommandAvailable, Note: "요청을 휴지통으로 옮깁니다."},
		local("capabilities"),
		{Name: "project create", Modes: []Mode{ModeUser}, Status: CommandAvailable, Note: "프로젝트 생성을 미리 보고 동의한 뒤 저장합니다."},
		{Name: "project edit", Modes: []Mode{ModeUser}, Status: CommandAvailable, Note: "프로젝트의 제목과 일정을 수정합니다."},
		{Name: "project restore", Modes: []Mode{ModeUser}, Status: CommandAvailable, Note: "프로젝트 복구 대상을 확인하고 저장합니다."},
		{Name: "project archive", Modes: []Mode{ModeUser}, Status: CommandAvailable, Note: "프로젝트 보관 대상을 확인하고 저장합니다."},
		{Name: "milestone create", Modes: []Mode{ModeUser}, Status: CommandAvailable, Note: "목표를 생성하고 선택한 프로젝트에 연결합니다."},
		{Name: "milestone edit", Modes: []Mode{ModeUser}, Status: CommandAvailable, Note: "목표의 제목과 일정을 수정합니다."},
		{Name: "milestone restore", Modes: []Mode{ModeUser}, Status: CommandAvailable, Note: "목표 복구 대상을 확인하고 저장합니다."},
		{Name: "milestone archive", Modes: []Mode{ModeUser}, Status: CommandAvailable, Note: "목표 보관 대상을 확인하고 저장합니다."},
		local("doctor"),
		{Name: "setup", Modes: []Mode{ModeUser}, Status: CommandAvailable, Note: "AI 도구의 설치 상태를 확인하고 터미널에서 선택한 도구의 설치를 안내합니다."},
		{Name: "update", Modes: []Mode{ModeUser}, Status: CommandAvailable, Note: "설치 스크립트로 설치한 CLI를 설치한 채널(riido 정식은 safe, riido-staging은 staging-safe) CDN 최신 패키지로 교체합니다; SHA256SUMS와 도우미 서명 검증 실패 시 기존 설치 유지; Riido 앱 포함 CLI와 agent mode는 exit 8"},
		{Name: "auth status", Modes: []Mode{ModeAgent, ModeUser}, Status: CommandAvailable, Note: "user mode는 서명된 보호 도우미의 저장 여부만 확인합니다; API 인증 확인은 whoami를 사용하세요"},
		{Name: "auth logout", Modes: []Mode{ModeUser}, Status: CommandAvailable, Note: noteUserMode},
		{Name: "auth login", Modes: []Mode{ModeUser}, Status: CommandAvailable, Note: noteUserMode + "; 기본/--browser PKCE만 지원합니다; --desktop/--with-token은 exit 8입니다"},
		agentRead("whoami"),
		agentRead("context get"),
		agentRead("context part"),
		agentRead("context changes"),
	}
	for _, sub := range []string{"get", "tree", "relations", "comments", "activity", "search"} {
		commands = append(commands, agentRead("work "+sub))
	}
	commands = append(commands, CommandCapability{Name: "work create", Modes: []Mode{ModeUser}, Status: CommandAvailable, Note: "팀에 작업을 만들고 --template-id로 문서 템플릿을 적용할 수 있습니다."})
	commands = append(commands, CommandCapability{Name: "work update", Modes: []Mode{ModeUser}, Status: CommandAvailable, Note: "제목·상태를 변경하거나 작업 관리 권한으로 본문·참여자·라벨·우선순위·추정치를 편집합니다. 본문에는 읽을 때의 --expected-revision이 필요합니다."})
	for _, sub := range []string{"work start", "work done"} {
		commands = append(commands, CommandCapability{Name: sub, Modes: []Mode{ModeUser}, Status: CommandAvailable, Note: "워크스페이스 작업 권한으로 제목이나 팀 상태를 변경합니다."})
	}
	commands = append(commands, CommandCapability{Name: "work delete-preview", Modes: []Mode{ModeUser}, Status: CommandAvailable, Note: "휴지통 항목의 영구 삭제 영향을 조회합니다."})
	commands = append(commands, CommandCapability{Name: "work delete", Modes: []Mode{ModeUser}, Status: CommandAvailable, Note: "휴지통 밖 하위 항목이 없을 때 브라우저에서 건별 영구 삭제를 승인합니다."})
	commands = append(commands, CommandCapability{Name: "work browse", Modes: []Mode{ModeUser}, Status: CommandAvailable, Note: "작업과 프로젝트, 목표, 백로그를 필터와 정렬 조건으로 조회합니다."})
	commands = append(commands, CommandCapability{Name: "work options", Modes: []Mode{ModeUser}, Status: CommandAvailable, Note: "사용 가능한 팀·프로젝트·목표와 팀별 참여자·상태·라벨·우선순위의 이름과 ID, 팀 추정 방식을 조회합니다."})
	for _, sub := range []string{"work list", "work mine"} {
		commands = append(commands, CommandCapability{Name: sub, Modes: []Mode{ModeUser}, Status: CommandAvailable, Note: "선택한 팀에서 작업 키와 제목을 페이지 단위로 조회합니다."})
	}
	commands = append(commands, CommandCapability{Name: "work branch", Modes: []Mode{ModeUser}, Status: CommandAvailable, Note: "작업에 저장된 Git 브랜치명을 출력합니다."})
	commands = append(commands, CommandCapability{Name: "work replies", Modes: []Mode{ModeUser}, Status: CommandAvailable, Note: noteUserMode + "; 원댓글의 --comment-id를 지정합니다. 프로젝트와 목표는 --locator-version 2와 --workspace를 사용하며 팀의 작업은 --team-id를 함께 사용합니다; 기존 component 조회에는 페이지가 없고 --kind 선택 시 --page/--limit과 원 --version을 사용합니다; 서버 댓글 조회 계약 배포가 필요합니다"})
	commands = append(commands, CommandCapability{Name: "work body", Modes: []Mode{ModeAgent, ModeUser}, Status: CommandAvailable, Note: noteUserMode + "; 작업 ID, --team-id, 원 version·byte offset으로 본문과 큰 typed 자료를 읽습니다; contentPage.selector는 댓글의 --comment-id/--page/--comments-limit 또는 미팅 보드의 --board-cursor/--board-limit으로 보존하세요; 서버 read-scope 계약 배포가 필요합니다; agent mode는 현재 권한의 live 부분 자료이며 work get의 version을 사용합니다"})
	commands = append(commands, agentRead("agents list"), agentRead("agents show"))
	commands = append(commands, agentRead("meeting list"), agentRead("meeting get"), CommandCapability{Name: "meeting delete", Modes: []Mode{ModeUser}, Status: CommandAvailable, Note: "일반 미팅을 확인한 뒤 별도 워크스페이스 동의로 휴지통에 옮깁니다."})
	commands = append(commands, CommandCapability{Name: "meeting comments", Modes: []Mode{ModeUser}, Status: CommandAvailable, Note: noteUserMode + "; 미팅 ID, --team-id, 답글의 --comment-id와 --page/--limit을 사용합니다; 다음 페이지에는 원 --version이 필요합니다; 서버 meeting 댓글 read-scope 계약 배포가 필요합니다"})
	commands = append(commands, CommandCapability{Name: "meeting body", Modes: []Mode{ModeUser}, Status: CommandAvailable, Note: noteUserMode + "; 미팅 ID, --team-id, 원 version·byte offset으로 본문과 큰 typed 자료를 읽습니다; contentPage.selector는 댓글의 --comment-id/--page/--comments-limit 또는 미팅 보드의 --board-cursor/--board-limit으로 보존하세요; 서버 read-scope 계약 배포가 필요합니다"})
	return CapabilitiesData{
		CLIVersion:            cliVersion,
		EnvelopeSchemaVersion: EnvelopeSchemaVersion,
		ContextIPCMethod:      IPCMethodContextRead,
		ContextIPCSchema:      ContextIPCSchemaVersion,
		Commands:              commands,
	}
}
