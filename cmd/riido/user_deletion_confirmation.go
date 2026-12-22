package main

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/standalonecli"
	"github.com/teamswyg/riido-daemon/internal/userapi"
)

const deletionConfirmationUsage = "riido work delete <휴지통-항목-ID> --workspace <ID> (--dry-run | --version <미리보기-버전> [--status]) [--json]"

func validDeletionVersion(version string) bool {
	if len(version) != 64 {
		return false
	}
	digest, err := hex.DecodeString(version)
	return err == nil && hex.EncodeToString(digest) == version
}

func (c contextIO) runDeletionConfirmation(raw []string) error {
	rid := contextcli.NewRequestID()
	args, err := c.parseArgs(raw, contextcli.ArgSpec{UseWorkspace: true, MaxPositionals: 1, Values: []string{"--version"}, Bools: []string{"--status", "--dry-run"}})
	if err != nil {
		return c.fail(wantsJSON(raw), rid, err)
	}
	if args.Help {
		fmt.Fprintln(c.stderr, deletionConfirmationUsage)
		fmt.Fprintln(c.stderr, "work delete-preview에서 확인한 항목 ID와 버전을 사용하세요. 브라우저 확인 주소를 열면 요청한 계정과 삭제 대상이 맞는지 확인하고 승인하세요. 터미널 대기가 끝난 뒤에도 승인할 수 있습니다. 결과는 --status로 확인하세요.")
		return nil
	}
	if args.Bool("--dry-run") {
		if args.Bool("--status") || args.HasValue("--version") {
			return c.fail(args.JSON, rid, contextcli.Fail(contextcli.CodeUsage, "삭제 미리보기는 --dry-run만 지정하세요", deletionConfirmationUsage))
		}
		if c.environment().Mode == contextcli.ModeAgent {
			return c.fail(args.JSON, rid, contextcli.Fail(contextcli.CodeUnsupported, "영구 삭제는 개인 CLI에서 승인해야 합니다", deletionConfirmationUsage))
		}
		return c.showDeletionPreview(args, rid)
	}
	version := args.Value("--version")
	if len(args.Positionals) != 1 || !workChangeID.MatchString(args.Positionals[0]) || !workChangeID.MatchString(args.Workspace) || !validDeletionVersion(version) {
		return c.fail(args.JSON, rid, contextcli.Fail(contextcli.CodeUsage, "delete-preview에서 확인한 대상과 버전이 필요합니다", deletionConfirmationUsage))
	}

	if c.environment().Mode == contextcli.ModeAgent {
		if args.Bool("--status") {
			return c.fail(args.JSON, rid, contextcli.Fail(contextcli.CodeUnsupported, "삭제 상태는 개인 CLI에서 확인하세요.", deletionConfirmationUsage))
		}
		return c.handOffDeletion(args, rid, standalonecli.TerminalTarget{Action: "trash-delete", Workspace: args.Workspace, Component: args.Positionals[0], Version: version})
	}
	id := args.Positionals[0]
	session, e := c.openUserSession(args)
	if e != nil {
		return c.fail(args.JSON, rid, deletionError(args, e))
	}
	ctx, cancel := context.WithTimeout(context.Background(), userWriteTimeout(args, c.canDecide(args)))
	defer cancel()
	completed, e := session.PermanentDeletionCompleted(ctx, args.Workspace, id, version)
	if e != nil {
		return c.fail(args.JSON, rid, deletionError(args, e))
	}
	var address string
	var opened bool
	if !completed && !args.Bool("--status") {
		preview, e := session.PermanentDeletionPreview(ctx, args.Workspace, id, userapi.ActivityPagination{Page: "1", Limit: "1"}, version)
		if e != nil {
			return c.fail(args.JSON, rid, deletionError(args, e))
		}
		if preview.OutsideTrash != 0 {
			return c.fail(args.JSON, rid, contextcli.Fail(contextcli.CodeConflict, fmt.Sprintf("휴지통 밖에 하위 항목 %d개가 있습니다", preview.OutsideTrash), "하위 항목을 먼저 정리한 뒤 delete-preview로 다시 확인하세요"))
		}
		interactive := c.canDecide(args)
		if interactive {
			items, err := deletionList(preview, func(page userapi.ActivityPagination) (*userapi.DeletionPreview, error) {
				return session.PermanentDeletionPreview(ctx, args.Workspace, id, page, version)
			})
			if errors.Is(err, userapi.ErrConflict) || errors.Is(err, userapi.ErrNotFound) {
				return c.fail(args.JSON, rid, deletionError(args, err))
			}
			if err != nil {
				return c.decisionError(err)
			}
			if err := c.decisionLine("info", fmt.Sprintf("워크스페이스 %s에서 하위 작업을 포함해 총 %d개를 삭제합니다.", args.Workspace, len(items))); err != nil {
				return c.decisionError(err)
			}
			for _, v := range items {
				if _, err := fmt.Fprintf(c.stderr, "  %s  %q\n", v.ID, v.Title); err != nil {
					return c.decisionError(err)
				}
			}
			if err := c.decisionLine("destructive", "영구 삭제하면 복구할 수 없습니다."); err != nil {
				return c.decisionError(err)
			}
			target := standalonecli.TerminalTarget{Action: "trash-delete", Workspace: args.Workspace, Component: id, Version: version}
			completed, e = session.TryTerminalDecision(ctx, target, c.confirmDecision(ctx, "계속하려면 ‘삭제’를 입력하세요. 취소하려면 Enter를 누르세요.", true))
			if e != nil {
				return c.decisionError(e)
			}
		}
		if !completed {
			address, opened, e = session.OpenDeletionConfirmation(ctx, args.Workspace, id, version, !args.NoInput && !args.JSON)
		}
		if e != nil {
			return c.fail(args.JSON, rid, deletionError(args, e))
		}
		if opened {
			fmt.Fprintln(c.stderr, humanTerminal(c.stderr).ApprovalSignal("waiting"), "영구 삭제 결과를 기다립니다.")
			ticker := time.NewTicker(2 * time.Second)
			defer ticker.Stop()
			for !completed && ctx.Err() == nil {
				select {
				case <-ctx.Done():
				case <-ticker.C:
					completed, e = session.PermanentDeletionCompleted(ctx, args.Workspace, id, version)
					if e != nil && ctx.Err() == nil {
						return c.fail(args.JSON, rid, deletionError(args, e))
					}
				}
			}
		}
	}
	result := struct {
		WorkspaceID     string `json:"workspaceId"`
		ComponentID     string `json:"componentId"`
		Version         string `json:"version"`
		Completed       bool   `json:"completed"`
		ConfirmationURL string `json:"confirmationUrl,omitempty"`
	}{args.Workspace, id, version, completed, address}
	if completed {
		result.ConfirmationURL = ""
	}
	return c.succeed(args.JSON, contextcli.NewEnvelope(rid, result), func(w io.Writer, _ any) {
		if completed {
			writeApprovalDone(w)
			fmt.Fprintln(w, "영구 삭제가 완료됐습니다.")
			return
		}
		fmt.Fprintf(w, "삭제 대상 %s · 워크스페이스 %s · 버전 %s\n", id, args.Workspace, version)
		printPendingDeletion(w, address, opened, deletionFollowUp(args, id, version, true))
	})
}

// Keep every option before the delimiter so IDs can start with a hyphen.
func deletionFollowUp(args contextcli.Args, id, version string, status bool) string {
	command := "work delete --workspace " + args.Workspace + " --version " + version
	if status {
		command += " --status"
	}
	return userFollowUp(args, command) + " -- " + id
}

// An absent completion record cannot distinguish a declined request from
// a decision that has not arrived yet.
func printPendingDeletion(w io.Writer, address string, opened bool, command string) {
	if address != "" && !opened {
		fmt.Fprintln(w, "아래 링크를 열어 삭제 대상을 확인하세요.")
	} else {
		fmt.Fprintln(w, "아직 삭제 완료를 확인하지 못했습니다.")
	}
	if address != "" {
		fmt.Fprintln(w, address)
	}
	fmt.Fprintln(w, "완료 확인", command)
}

func deletionError(args contextcli.Args, err error) *contextcli.CLIError {
	switch {
	case errors.Is(err, userapi.ErrConflict):
		return contextcli.Fail(contextcli.CodeConflict, "삭제 대상 또는 버전이 변경되었습니다", "이전 링크를 사용하지 마세요. --version 없이 work delete-preview --page 1로 첫 페이지부터 대상과 새 버전을 다시 확인하세요.")
	case errors.Is(err, userapi.ErrNotFound):
		return contextcli.Fail(contextcli.CodeNotFound, "휴지통에서 대상을 찾을 수 없습니다", "이미 삭제하거나 복원했는지 확인하세요. 휴지통에 남은 대상은 work delete-preview로 다시 확인하세요.")
	}
	return userAuthErrorFor(args, err)
}
