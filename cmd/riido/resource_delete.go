package main

import (
	"context"
	"encoding/hex"
	"fmt"
	"io"
	"time"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/standalonecli"
	"github.com/teamswyg/riido-daemon/internal/userapi"
)

const resourceDeleteUsage = "riido resource delete --work <KEY|ID> --file-id <ID> [--team-id <ID>] [--workspace <ID>] [--version <SHA256> --confirm | --version <SHA256> --status] [--json]"

func (c contextIO) runResourceDelete(raw []string) error {
	id := contextcli.NewRequestID()
	a, e := c.parseUserWorkArgs(raw, contextcli.ArgSpec{Values: []string{"--work", "--team-id", "--file-id", "--version"}, Bools: []string{"--confirm", "--status"}}, true)
	if e != nil {
		return c.fail(wantsJSON(raw), id, e)
	}
	if a.Help {
		fmt.Fprintln(c.stderr, resourceDeleteUsage)
		return nil
	}
	file, v := a.Value("--file-id"), a.Value("--version")
	confirm, status := a.Bool("--confirm"), a.Bool("--status")
	digest, err := hex.DecodeString(v)
	if !userapi.ValidThreadReadID(file) || a.Value("--work") == "" || confirm && status || (confirm || status) != (v != "") || v != "" && (err != nil || len(digest) != 32 || hex.EncodeToString(digest) != v) {
		return c.fail(a.JSON, id, contextcli.Fail(contextcli.CodeUsage, "작업과 파일 ID를 지정하세요. 승인과 상태 확인에는 미리보기 버전이 필요합니다.", resourceDeleteUsage))
	}
	work, team, e := userWorkTarget(a, a.Value("--work"))
	if e != nil {
		return c.fail(a.JSON, id, e)
	}
	if c.environment().Mode == contextcli.ModeAgent {
		if !confirm || team == "" {
			return c.fail(a.JSON, id, contextcli.Fail(contextcli.CodeUnsupported, "첨부 삭제는 사용자의 확인이 필요합니다.", resourceDeleteUsage))
		}
		return c.handOffDeletion(a, id, standalonecli.TerminalTarget{Action: "attachment-delete", Workspace: a.Workspace, Team: team, Component: work, File: file, Version: v})
	}
	session, err := c.openUserSession(a)
	if err != nil {
		return c.fail(a.JSON, id, userAuthErrorFor(a, err))
	}
	ctx, cancel := context.WithTimeout(context.Background(), userWriteTimeout(a, c.canDecide(a)))
	defer cancel()
	p, err := session.AttachmentPreview(ctx, work, team, a.Workspace, file, v)
	if err != nil {
		return c.fail(a.JSON, id, userAuthErrorFor(a, err))
	}
	var address string
	var opened bool
	if !p.Completed && confirm {
		interactive := c.canDecide(a)
		if interactive {
			if err := c.decisionLine("info", fmt.Sprintf("작업 %q (%s)\n  첨부 파일 %q (%d바이트)", p.Title, p.Work, p.Name, p.Size)); err != nil {
				return c.decisionError(err)
			}
			if err := c.decisionLine("destructive", "영구 삭제하면 복구할 수 없습니다."); err != nil {
				return c.decisionError(err)
			}
			target := standalonecli.TerminalTarget{Action: "attachment-delete", Team: p.Team, Component: p.Work, File: p.ID, Version: p.Version}
			p.Completed, err = session.TryTerminalDecision(ctx, target, c.confirmDecision(ctx, "첨부 파일을 영구 삭제할까요? (y/N)", false))
			if err != nil {
				return c.decisionError(err)
			}
		}
		if !p.Completed {
			address, opened, err = session.OpenAttachmentDeletion(ctx, p, !a.NoInput && !a.JSON)
		}
		if err != nil {
			return c.fail(a.JSON, id, userAuthErrorFor(a, err))
		}
		if opened {
			fmt.Fprintln(c.stderr, humanTerminal(c.stderr).ApprovalSignal("waiting"), "파일명을 확인하세요. 영구 삭제 결과를 기다립니다.")
			ticker := time.NewTicker(2 * time.Second)
			defer ticker.Stop()
		wait:
			for !p.Completed {
				select {
				case <-ctx.Done():
					break wait
				case <-ticker.C:
					next, err := session.AttachmentPreview(ctx, p.Work, p.Team, "", file, v)
					if ctx.Err() != nil {
						break wait
					}
					if err != nil {
						return c.fail(a.JSON, id, userAuthErrorFor(a, err))
					}
					p = next
				}
			}
		}
	}
	if p.Completed {
		address = ""
	}
	return c.succeed(a.JSON, contextcli.NewEnvelope(id, map[string]any{"mode": "user", "file": p, "completed": p.Completed, "confirmation_url": address}), func(w io.Writer, _ any) {
		if p.Completed {
			writeApprovalDone(w)
			fmt.Fprintf(w, "첨부 파일 %s 삭제 완료\n", p.ID)
			return
		}
		fmt.Fprintf(w, "작업 %q · 첨부 %q · %d바이트\n", p.Title, p.Name, p.Size)
		command := fmt.Sprintf("resource delete --work %s --team-id %s --file-id %s --version %s", p.Work, p.Team, p.ID, p.Version)
		if !status && !confirm {
			fmt.Fprintln(w, "선택한 첨부 파일이 영구 삭제됩니다. 복구할 수 없습니다.")
			fmt.Fprintln(w, userFollowUp(a, command+" --confirm"))
			return
		}
		printPendingDeletion(w, address, opened, userFollowUp(a, command+" --status"))
	})
}
