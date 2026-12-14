package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/teamswyg/riido-daemon/internal/cliui"
	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/standalonecli"
	"github.com/teamswyg/riido-daemon/internal/userapi"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

func (c contextIO) canDecide(a contextcli.Args) bool {
	in, _ := c.stdin.(*os.File)
	out, _ := c.stderr.(*os.File)
	return !a.NoInput && !a.JSON && in != nil && out != nil && cliui.ForegroundTerminal(in) && cliui.ForegroundTerminal(out) && c.environment().Mode != contextcli.ModeAgent
}

// A foreground decision needs its target and warning even when styling is off.
// Callers gate the prompt with canDecide, independently of color support.
func (c contextIO) decisionLine(kind, message string) error {
	if c.stderr == nil {
		return io.ErrClosedPipe
	}
	_, err := fmt.Fprintln(c.stderr, humanTerminal(c.stderr).ApprovalSignal(kind), message)
	return err
}

func (c contextIO) signal(kind, message string) {
	if humanTerminal(c.stderr).Interactive || c.canDecide(contextcli.Args{}) {
		_ = c.decisionLine(kind, message)
	}
}

func (c contextIO) confirmDecision(ctx context.Context, question string, bulk bool) func() error {
	return func() error {
		tty, err := os.Open("/dev/tty")
		if err != nil {
			return standalonecli.ErrDecisionFailed
		}
		defer tty.Close()
		if !cliui.ForegroundTerminal(tty) {
			return standalonecli.ErrDecisionFailed
		}
		err = askDecision(ctx, tty, c.stderr, humanTerminal(c.stderr), question, bulk)
		if err == nil {
			c.signal("waiting", "기기에서 본인 확인을 완료하세요.")
		}
		return err
	}
}

func askDecision(ctx context.Context, in io.Reader, out io.Writer, term cliui.Terminal, question string, bulk bool) error {
	r := bufio.NewReader(in)
	for {
		if ctx.Err() != nil {
			return standalonecli.ErrDecisionCancelled
		}
		if _, err := fmt.Fprint(out, term.ApprovalSignal("prompt"), " ", question, " "); err != nil {
			return standalonecli.ErrDecisionFailed
		}
		raw, err := r.ReadSlice('\n')
		if err != nil || ctx.Err() != nil {
			return standalonecli.ErrDecisionCancelled
		}
		input := strings.TrimSuffix(strings.TrimSuffix(string(raw), "\n"), "\r")
		switch input {
		case "", "n", "N", "\x1b":
			return standalonecli.ErrDecisionCancelled
		}
		if bulk && input == "삭제" || !bulk && (input == "y" || input == "Y") {
			return nil
		}
		hint := "Y 또는 N을 입력하세요."
		if bulk {
			hint = "삭제하려면 ‘삭제’를 정확히 입력하세요. 취소하려면 Enter를 누르세요."
		}
		fmt.Fprintln(out, term.ApprovalSignal("warning"), hint)
	}
}

func (c contextIO) decisionError(err error) error {
	kind, message := "failed", "확인을 완료하지 못해 요청을 중단했습니다."
	switch {
	case errors.Is(err, standalonecli.ErrDecisionCancelled):
		kind, message = "cancelled", "요청을 취소했습니다."
	case errors.Is(err, standalonecli.ErrDecisionUnknown):
		message = "처리 결과를 확인하지 못했습니다. 다시 요청하기 전에 결과를 확인하세요."
	default:
		err = standalonecli.ErrDecisionFailed
	}
	if c.decisionLine(kind, message) != nil {
		return err
	}
	// main must not print a second, untranslated error after the user-facing line.
	return errors.Join(reportedExit{code: 1}, err)
}

// Fetch every page against the same immutable preview before asking for input.
func deletionList(first *userapi.DeletionPreview, fetch func(userapi.ActivityPagination) (*userapi.DeletionPreview, error)) ([]userapi.DeletionItem, error) {
	if first == nil || first.Total <= 0 || first.OutsideTrash != 0 {
		return nil, standalonecli.ErrDecisionFailed
	}
	var items []userapi.DeletionItem
	seen := map[string]bool{}
	for n := 1; len(items) < first.Total; n++ {
		page := first
		if first.Total > len(first.Items) {
			var err error
			page, err = fetch(userapi.ActivityPagination{Page: strconv.Itoa(n), Limit: "50"})
			if err != nil {
				return nil, err
			}
		}
		if page == nil || page.Version != first.Version || page.TargetID != first.TargetID || page.Total != first.Total || page.OutsideTrash != 0 || len(page.Items) == 0 {
			return nil, standalonecli.ErrDecisionFailed
		}
		for _, v := range page.Items {
			if v.ID == "" || seen[v.ID] || !v.InTrash {
				return nil, standalonecli.ErrDecisionFailed
			}
			seen[v.ID] = true
			items = append(items, v)
		}
	}
	if len(items) != first.Total || !seen[first.TargetID] {
		return nil, standalonecli.ErrDecisionFailed
	}
	return items, nil
}

func (c contextIO) organizationPreview(i userapi.OrganizationInput) string {
	c.signal("info", fmt.Sprintf("워크스페이스 %q", i.WorkspaceID))
	switch i.Action {
	case "workspace-create":
		return fmt.Sprintf("워크스페이스 %q을 만들까요?", i.Name)
	case "workspace-rename":
		return fmt.Sprintf("워크스페이스 이름을 %q으로 바꿀까요?", i.Name)
	case "team-create":
		return fmt.Sprintf("비공개 팀 %q (%q)을 만들까요?", i.Name, i.TeamKey)
	case "team-rename":
		return fmt.Sprintf("팀 %q의 이름을 %q으로 바꿀까요?", i.TeamID, i.Name)
	case "workspace-delete":
		c.signal("destructive", "워크스페이스를 삭제하면 모든 멤버가 접근할 수 없게 됩니다.")
	case "team-delete":
		c.signal("destructive", fmt.Sprintf("팀 %q을 삭제합니다.", i.TeamID))
	case "member-invite":
		c.signal("warning", fmt.Sprintf("%q을 %q 역할로 초대합니다.", i.Email, i.Role))
	case "member-role":
		c.signal("warning", fmt.Sprintf("멤버 %q의 역할을 %q으로 변경합니다.", i.MemberID, i.Role))
	}
	return ""
}

func isDecisionError(err error) bool {
	return errors.Is(err, standalonecli.ErrDecisionCancelled) || errors.Is(err, standalonecli.ErrDecisionFailed) || errors.Is(err, standalonecli.ErrDecisionUnknown)
}

func writeApprovalDone(w io.Writer) {
	if t := humanTerminal(w); t.Interactive {
		fmt.Fprint(w, t.ApprovalSignal("done"), " ")
	}
}

var permissionLabels = map[string]string{
	userauth.WorkWriteScope:          "작업 만들기와 제목 및 상태 변경",
	userauth.WorkManageScope:         "작업 편집, 보관 및 복구",
	userauth.WorkMaterialsScope:      "작업 자료 변경",
	userauth.WorkRelationsScope:      "작업 간 연결 변경",
	userauth.WorkHierarchyScope:      "상위 작업 변경",
	userauth.WorkDatesScope:          "시작일과 마감일 변경",
	userauth.CommentWriteScope:       "댓글과 답글 작성",
	userauth.CommentManageScope:      "내 댓글 수정 및 삭제",
	userauth.ReactionWriteScope:      "이모지 반응 추가",
	userauth.PlanningManageScope:     "작업 계획 변경",
	userauth.ProjectManageScope:      "프로젝트와 목표 변경",
	userauth.DocumentManageScope:     "본문 편집과 복원",
	userauth.MeetingScheduleScope:    "미팅 일정 변경",
	userauth.MeetingTrashScope:       "미팅 휴지통 이동",
	userauth.MeetingEditScope:        "미팅 편집",
	userauth.MeetingOrganizeScope:    "미팅 링크와 보드 변경",
	userauth.NotificationManageScope: "알림 읽음 처리와 구독 변경",
	userauth.SessionWriteScope:       "외부 세션 연결과 기록",
	userauth.AgentExecuteScope:       "에이전트 실행",
}

func (c contextIO) permissionRequest(scope string, bundled bool) {
	label := permissionLabels[scope]
	if label == "" {
		label = "이 작업"
	}
	c.signal("info", label+" 권한이 필요합니다.")
	if bundled {
		c.signal("next", "브라우저에서 함께 허용할 항목을 선택하세요.")
	} else {
		c.signal("next", "브라우저에서 권한을 확인하세요.")
	}
}

// Agent commands never load personal credentials, auto-open a URL, or report
// completion. Send the pinned target to a human in the matching workspace.
func (c contextIO) handOffDeletion(a contextcli.Args, id string, t standalonecli.TerminalTarget) error {
	env := c.environment()
	origin, _, err := c.userAPIOrigin(a)
	address, urlErr := standalonecli.DeletionReviewURL(origin, t)
	if err != nil || urlErr != nil || env.Mode != contextcli.ModeAgent || env.WorkspaceID == "" || t.Workspace != "" && env.WorkspaceID != t.Workspace || env.TaskID != "" && env.TaskID != t.Component {
		return c.fail(a.JSON, id, contextcli.Fail(contextcli.CodeUnsupported, "영구 삭제는 사용자 승인이 필요합니다.", "개인 CLI에서 삭제할 항목을 확인하세요."))
	}
	target := t.Component
	if t.File != "" {
		target += " / " + t.File
	}
	return c.fail(a.JSON, id, contextcli.Fail(contextcli.CodeUnsupported, "영구 삭제를 실행하지 않았습니다. 사용자 확인이 필요합니다.", "대상 "+target+"을 브라우저에서 직접 확인하세요. "+address))
}
