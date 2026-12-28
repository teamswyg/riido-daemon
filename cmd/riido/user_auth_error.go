package main

import (
	"context"
	"errors"
	"net/http"
	"runtime"

	"github.com/teamswyg/riido-daemon/internal/cliconfig"
	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/securecredential"
	"github.com/teamswyg/riido-daemon/internal/standalonecli"
	"github.com/teamswyg/riido-daemon/internal/userapi"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

func authRequired(reason, message, next string) *contextcli.CLIError {
	e := contextcli.Fail(contextcli.CodeAuthRequired, message, next)
	e.Reason = reason
	return e
}

func userAuthErrorFor(args contextcli.Args, err error) *contextcli.CLIError {
	interactive := "개인 터미널에서 같은 명령을 실행하세요."
	if args.NoInput {
		interactive = "개인 터미널에서 --no-input을 빼고 같은 명령을 실행하세요."
	}
	switch {
	case errors.Is(err, standalonecli.ErrWriteRefreshRequired):
		return authRequired("WRITE_REFRESH_REQUIRED", "쓰기 권한을 갱신해야 합니다", "같은 요청 키로 다시 실행하세요. 기존 동의로 갱신을 먼저 시도합니다")
	case errors.Is(err, standalonecli.ErrWriteConsentRequired):
		return authRequired("WRITE_CONSENT_REQUIRED", "이 워크스페이스의 쓰기 권한 승인이 필요합니다", interactive+" 승인 창에서 이 워크스페이스의 쓰기 권한을 확인하세요.")
	case errors.Is(err, standalonecli.ErrDesktopUnavailable):
		return contextcli.Fail(contextcli.CodeUnavailable, "이 환경의 Riido Desktop 인증을 열 수 없습니다", "호환되는 Riido 앱 설치·로그인을 확인하거나 "+browserLoginFollowUp(args)+" 를 실행하세요")
	case errors.Is(err, cliconfig.ErrInvalid), errors.Is(err, cliconfig.ErrUnavailable), errors.Is(err, cliconfig.ErrConflict):
		return settingsError(err)
	case errors.Is(err, userauth.ErrAgentReadUnsupported):
		return contextcli.Fail(contextcli.CodeUnsupported, "이 API 환경에서는 Agent 조회를 지원하지 않습니다", "Riido production 또는 staging API origin을 사용하세요")
	case errors.Is(err, userauth.ErrAgentReadIncomplete):
		return contextcli.Fail(contextcli.CodeIncomplete, "Agent 응답이 16 MiB 한도를 초과해 조회를 완료하지 못했습니다", "일부 결과는 반환하지 않았습니다. Riido 화면에서 확인하세요")
	case errors.Is(err, userauth.ErrThreadReadUnsupported):
		return contextcli.Fail(contextcli.CodeUnsupported, "이 API 환경에서는 대화 조회를 지원하지 않습니다", "Riido production 또는 staging API origin을 사용하세요")
	case errors.Is(err, userauth.ErrThreadReadIncomplete):
		return contextcli.Fail(contextcli.CodeIncomplete, "대화 응답이 16 MiB 한도를 초과해 조회를 완료하지 못했습니다", "현재 API는 대화 페이지 조회를 지원하지 않습니다. Riido 화면에서 확인하세요")
	case errors.Is(err, userapi.ErrThreadNotRetained):
		return contextcli.Fail(contextcli.CodeNotFound, "현재 권한으로 볼 수 있는 서버 보관분에 해당 대화가 없습니다", "작업·대화 ID를 확인하세요. 과거에 대화가 없었다는 의미는 아닙니다")
	case errors.Is(err, userauth.ErrNotAuthenticated):
		return authRequired("LOGIN_REQUIRED", "Riido CLI 로그인이 필요합니다", loginFollowUp(args))
	case errors.Is(err, userauth.ErrDocumentServerReplacing):
		return contextcli.Fail(contextcli.CodeUnavailable, "문서 서버를 교체하는 중이라 저장하지 않았습니다. 문서는 바뀌지 않았습니다", "몇 분 뒤 같은 입력과 같은 요청 키로 다시 실행하세요. 그때 충돌로 안내되면 최신 본문을 다시 읽고 변경 내용을 확인하세요")
	case errors.Is(err, userauth.ErrReauthRequired), errors.Is(err, userapi.ErrAuthentication):
		return authRequired("REAUTH_REQUIRED", "기존 로그인을 사용할 수 없어 다시 로그인해야 합니다", loginFollowUp(args))
	case errors.Is(err, userauth.ErrConfirmationCancelled):
		return authRequired("DEVICE_CONFIRMATION_CANCELLED", "기기에서 본인 확인을 취소했습니다", "계속하려면 같은 명령을 다시 실행하세요")
	case errors.Is(err, userauth.ErrStoreLocked):
		return authRequired("DEVICE_CONFIRMATION_REQUIRED", "기기에서 본인 확인이 필요합니다", interactive+" 기기에서 본인을 확인하세요.")
	case errors.Is(err, securecredential.ErrUnavailable):
		switch runtime.GOOS {
		case "linux":
			return contextcli.Fail(contextcli.CodeUnsupported, "Linux 인증 보호 서비스를 사용할 수 없습니다", "관리자에게 Linux 릴리스의 linux-custody 설치와 TPM2·polkit 상태를 확인해 달라고 요청하세요")
		case "windows":
			return contextcli.Fail(contextcli.CodeUnsupported, "Windows에서 로그인 보호 기능을 사용할 수 없습니다", "riido doctor로 CLI와 인증 도우미 등록을 확인하세요. 문제가 계속되면 관리자에게 문의하세요")
		}
		return contextcli.Fail(contextcli.CodeUnsupported, "서명된 CLI 인증 보호 도우미를 사용할 수 없습니다", "Riido CLI의 인증 보호 도우미 설치와 서명을 확인하세요")
	case errors.Is(err, userapi.ErrInvalidResponse):
		return contextcli.Fail(contextcli.CodeUnavailable, "사용자 API 응답을 확인할 수 없습니다", "다시 시도한 뒤 문제가 계속되면 명령 이름과 요청 ID를 지원팀에 알려 주세요")
	case errors.Is(err, userapi.ErrUnavailable):
		return contextcli.Fail(contextcli.CodeUnavailable, "사용자 API에 연결할 수 없습니다", "잠시 후 다시 조회하세요")
	case errors.Is(err, userapi.ErrPermission):
		return contextcli.Fail(contextcli.CodePermissionDenied, "현재 사용자에게 이 자료의 열람 권한이 없습니다", "로그인 계정과 작업 권한을 확인하세요")
	case errors.Is(err, userapi.ErrNotFound):
		return contextcli.Fail(contextcli.CodeNotFound, "요청한 자료를 찾을 수 없습니다", "작업 ID와 팀 ID를 확인하세요")
	case errors.Is(err, userapi.ErrRateLimited):
		return contextcli.Fail(contextcli.CodeRateLimited, "요청 한도를 초과했습니다", "잠시 뒤 다시 시도하세요")
	case errors.Is(err, userapi.ErrAmbiguousWorkReference):
		return contextcli.Fail(contextcli.CodeConflict, "표시 키에 해당하는 작업이 여러 개입니다", "작업의 실제 ID와 --team-id를 지정하세요")
	case errors.Is(err, userapi.ErrDataIntegrity):
		return contextcli.Fail(contextcli.CodeDataIntegrity, "작업 자료가 올바르지 않아 읽을 수 없습니다", "다시 실행해도 같습니다. Riido 화면에서 작업을 확인하고, 계속되면 관리자에게 알려 주세요")
	case errors.Is(err, userapi.ErrConflict):
		return contextcli.Fail(contextcli.CodeConflict, "자료가 변경되어 기존 페이지를 이어 읽을 수 없습니다", "맥락을 다시 조회해 새 version의 첫 페이지부터 읽으세요")
	case errors.Is(err, userapi.ErrInvalidRequest):
		return contextcli.Fail(contextcli.CodeUsage, "자료 조회의 페이지 또는 입력이 올바르지 않습니다", "원 응답의 version과 다음 페이지 값을 사용하고 명령의 --help를 확인하세요")
	case errors.Is(err, userauth.ErrLoggedOut):
		next := "riido auth status"
		if !args.JSON && cliconfig.ValidProfile(args.Profile) {
			next = userFollowUp(args, "auth status")
		}
		return authRequired("SESSION_CHANGED", "요청 중 CLI 인증이 변경되었습니다", next+" 이후 다시 실행하세요")
	case errors.Is(err, standalonecli.ErrLogoutRemoteIncomplete):
		return contextcli.Fail(contextcli.CodeIncomplete, "로컬 자격은 삭제했으나 서버 인증 폐기를 확인하지 못했습니다", "서버 연결의 폐기 상태를 확인하세요")
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return contextcli.Fail(contextcli.CodeUnavailable, "CLI 인증 또는 조회가 취소되었거나 시간이 초과됐습니다", "OS 확인 창과 서버 연결 상태를 확인한 뒤 다시 실행하세요")
	}
	var authErr *userauth.Error
	if errors.As(err, &authErr) {
		if authErr.Code == "WORK_CHANGE_RATE_LIMITED" {
			return contextcli.Fail(contextcli.CodeRateLimited, "변경 요청이 너무 많습니다", "잠시 기다린 후 같은 입력과 요청 키로 재시도하세요")
		}
		if authErr.Code == "WORK_CHANGE_LIMIT" {
			limit := contextcli.Fail(contextcli.CodeRateLimited, "워크스페이스의 생성 또는 변경 한도를 초과했습니다", "워크스페이스 요금제와 사용량을 확인하세요")
			limit.NoRetry = true
			return limit
		}
		if authErr.Code == "DESKTOP_UNAVAILABLE" {
			return userAuthErrorFor(args, standalonecli.ErrDesktopUnavailable)
		}
		if authErr.Code == "DESKTOP_LOGIN_REQUIRED" {
			return contextcli.Fail(contextcli.CodeAuthRequired, "Riido Desktop에 로그인이 필요합니다", "앱에서 로그인하거나 "+browserLoginFollowUp(args)+" 를 실행하세요")
		}
		if authErr.Code == "AUTH_ORIGIN_MISMATCH" {
			return contextcli.Fail(contextcli.CodeAuthRequired, "서버에서 Desktop 로그인 기원을 확인하지 못했습니다", "서버·앱 버전을 확인하거나 "+browserLoginFollowUp(args)+" 를 실행하세요")
		}
		if authErr.Code == "SESSION_TARGET_NOT_FOUND" {
			return contextcli.Fail(contextcli.CodeNotFound, "현재 계정에서 이 작업에 사용할 스레드를 찾을 수 없습니다", "작업과 스레드 ID를 확인하고, 접근 가능한 에이전트에 본인이 요청한 완료된 실행을 선택하세요")
		}
		if authErr.Code == "STORAGE_ERROR" {
			return userAuthErrorFor(args, securecredential.ErrUnavailable)
		}
		if authErr.Code == "INVALID_CONFIG" {
			return contextcli.Fail(contextcli.CodeUsage, "CLI API 주소 설정이 올바르지 않습니다", "RIIDO_CLI_API_URL에는 HTTPS API origin을 지정하세요")
		}
		if authErr.StatusCode == http.StatusTooManyRequests {
			return contextcli.Fail(contextcli.CodeRateLimited, "요청 한도를 초과했습니다", "잠시 뒤 다시 시도하세요")
		}
		switch authErr.Code {
		case "INSTALLATION_POLICY_UNKNOWN":
			return contextcli.Fail(contextcli.CodeUnavailable, "기기 연결 상태를 확인할 수 없습니다", "로그아웃하거나 연결을 해제하지 마세요. 잠시 후 "+userFollowUp(args, "doctor --check-api")+" 로 확인하세요")
		case "INSTALLATION_BLOCKED":
			return contextcli.Fail(contextcli.CodePermissionDenied, "이 기기의 CLI 사용이 차단되었습니다", "기기 연결을 유지하고 관리자에게 문의하세요")
		case "INVALID_RESPONSE":
			return contextcli.Fail(contextcli.CodeUnavailable, "인증 응답을 확인할 수 없습니다", "현재 로그인을 유지하고 CLI 버전과 요청 ID를 지원팀에 알려 주세요")
		case "REQUEST_REJECTED":
			return contextcli.Fail(contextcli.CodeUnavailable, "서버가 CLI 인증 요청을 거절했습니다", "CLI 버전과 선택한 환경을 확인하세요")
		case "HTTP_ERROR":
			if authErr.StatusCode == 0 {
				return contextcli.Fail(contextcli.CodeUnavailable, "네트워크 요청을 완료하지 못했습니다", "연결을 확인하고 잠시 후 다시 시도하세요")
			}
			return contextcli.Fail(contextcli.CodeUnavailable, "인증 서버에서 요청을 처리하지 못했습니다", "로그인을 유지하고 잠시 후 "+userFollowUp(args, "doctor --check-api")+" 로 확인하세요")
		}
		if authErr.Code == "AUTH_DENIED" {
			return contextcli.Fail(contextcli.CodeAuthRequired, "CLI 인증이 승인되지 않았습니다", loginFollowUp(args))
		}
	}
	return contextcli.Fail(contextcli.CodeUnavailable, "CLI 인증 또는 사용자 API 요청을 완료하지 못했습니다", "계정·연결 상태를 확인한 뒤 다시 실행하세요")
}
