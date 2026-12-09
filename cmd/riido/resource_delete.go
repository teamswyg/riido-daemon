package main

import (
	"context"
	"encoding/hex"
	"fmt"
	"io"
	"time"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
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
	if c.environment().Mode == contextcli.ModeAgent {
		return c.fail(a.JSON, id, contextcli.Fail(contextcli.CodeUnsupported, "첨부 삭제는 개인 CLI에서 지원합니다.", resourceDeleteUsage))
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
	session, err := c.openUserSession(a)
	if err != nil {
		return c.fail(a.JSON, id, userAuthError(err))
	}
	ctx, cancel := context.WithTimeout(context.Background(), a.Timeout)
	defer cancel()
	p, err := session.AttachmentPreview(ctx, work, team, a.Workspace, file, v)
	if err != nil {
		return c.fail(a.JSON, id, userAuthError(err))
	}
	var address string
	if !p.Completed && confirm {
		var opened bool
		address, opened, err = session.OpenAttachmentDeletion(ctx, p, !a.NoInput && !a.JSON)
		if err != nil {
			return c.fail(a.JSON, id, userAuthError(err))
		}
		if opened {
			fmt.Fprintln(c.stderr, "브라우저에서 파일명과 작업을 확인하고 삭제를 승인하세요.")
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
						return c.fail(a.JSON, id, userAuthError(err))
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
			fmt.Fprintf(w, "첨부 파일 %s 삭제 완료\n", p.ID)
			return
		}
		fmt.Fprintf(w, "작업 %q · 첨부 %q · %d바이트\n", p.Title, p.Name, p.Size)
		if !status && !confirm {
			fmt.Fprintln(w, "선택한 첨부 파일이 영구 삭제됩니다. 복구할 수 없습니다.")
			fmt.Fprintf(w, "riido resource delete --work %s --team-id %s --file-id %s --version %s --confirm\n", p.Work, p.Team, p.ID, p.Version)
			return
		}
		if address != "" {
			fmt.Fprintln(w, address)
		}
		fmt.Fprintf(w, "삭제 미완료 · riido resource delete --work %s --team-id %s --file-id %s --version %s --status\n", p.Work, p.Team, p.ID, p.Version)
	})
}
