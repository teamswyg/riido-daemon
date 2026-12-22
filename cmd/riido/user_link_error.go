package main

import (
	"errors"
	"net/http"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/securecredential"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

func userLinkError(args contextcli.Args, err error) *contextcli.CLIError {
	return userLinkErrorFor(args, err, "auth link")
}

// The transfer API also returns device link transport errors. Retrying a
// transfer must resume its journal, not start a new link operation.
func userLinkErrorFor(args contextcli.Args, err error, retryCommand string) *contextcli.CLIError {
	var remote *userauth.DeviceLinkError
	var local *contextcli.CLIInstallationLinkError
	code := ""
	if errors.As(err, &remote) {
		code = remote.Code
		if code != "LINK_ALREADY_LINKED" && (remote.StatusCode == http.StatusConflict || remote.StatusCode == http.StatusGone) {
			code = "LINK_REPAIR_REQUIRED"
		}
	}
	if errors.As(err, &local) {
		code = local.Code
	}
	switch code {
	case "LINK_DEVICE_NOT_READY":
		result := contextcli.Fail(contextcli.CodeConflict, "이 기기의 실행 상태를 확인할 수 없어 새 CLI 연결을 시작할 수 없습니다", "기존 CLI 로그인을 계속 사용하세요. 기기 연결이 필요하면 Riido 지원팀에 문의하세요")
		result.NoRetry = true
		return result
	case "LINK_READINESS_UNSUPPORTED":
		return contextcli.Fail(contextcli.CodeConflict, "현재 Riido Desktop에서 새 CLI 연결 가능 여부를 확인할 수 없습니다", "기존 CLI 로그인을 계속 사용하고 Riido Desktop 업데이트를 확인하세요")
	case "LINK_ALREADY_LINKED":
		result := contextcli.Fail(contextcli.CodeConflict, "이미 기기에 연결된 CLI 설치입니다", "재로그인이나 repair로 연결 기기가 바뀌지 않습니다. 기존 기기 연결을 확인하세요")
		result.NoRetry = true
		return result
	case "LINK_APPROVAL_EXPIRED":
		return contextcli.Fail(contextcli.CodeConflict, "기기 연결 승인 요청이 만료됐습니다", "로그인은 유지됩니다. "+deviceApproval(args, "auth link --restart")+" 로 새 승인 요청을 시작하세요")
	case "LINK_RESTART_NOT_REQUIRED":
		return contextcli.Fail(contextcli.CodeConflict, "다시 시작할 수 있는 만료 요청이 없습니다", "기존 요청은 유지됩니다. "+deviceRetry(args, "auth link")+" 로 상태를 확인하세요")
	case "LINK_APPROVAL_REQUIRED":
		return contextcli.Fail(contextcli.CodeAuthRequired, "기기 연결에는 브라우저 승인과 OS 사용자 확인이 필요합니다", "기존 요청은 유지됩니다. --no-input 없이 "+deviceApproval(args, "auth link")+" 를 실행하세요")
	case "LINK_BINDING_MISMATCH", "LINK_REQUEST_CHANGED":
		return contextcli.Fail(contextcli.CodeConflict, "기존 요청의 계정·설치 키·기기가 현재 상태와 다릅니다", "기존 요청은 유지됩니다. 원래 계정과 기기를 확인하세요")
	case "LINK_PROOF_EXPIRED", "LINK_REPAIR_REQUIRED":
		return contextcli.Fail(contextcli.CodeConflict, "기기 연결 요청을 다시 승인할 준비가 필요합니다", "기존 요청은 유지됩니다. 자동 재승인·초기화는 지원하지 않습니다")
	case "LINK_DAEMON_UNAVAILABLE":
		return contextcli.Fail(contextcli.CodeDaemonUnreachable, "기기 연결을 확인할 daemon에 연결할 수 없습니다", "기존 요청은 유지됩니다. 원래 Riido Desktop 기기에서 다시 실행하세요")
	case "LINK_RATE_LIMITED":
		return contextcli.Fail(contextcli.CodeRateLimited, "기기 연결 요청 한도를 초과했습니다", "기존 요청은 유지됩니다. 잠시 뒤 "+deviceRetry(args, retryCommand)+" 를 다시 실행하세요")
	}
	if code != "" {
		return contextcli.Fail(contextcli.CodeUnavailable, "서버에서 기기 연결 완료를 확인하지 못했습니다", "기존 요청은 유지됩니다. 잠시 뒤 "+deviceRetry(args, retryCommand)+" 를 다시 실행하세요")
	}
	if errors.Is(err, securecredential.ErrNotFound) {
		return contextcli.Fail(contextcli.CodeConflict, "기존 설치 키를 찾을 수 없습니다", "기존 요청은 유지됩니다. 원래 OS 계정과 인증 보호 도우미를 확인하세요")
	}
	return userAuthErrorFor(args, err)
}
