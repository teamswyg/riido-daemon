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

const deletionConfirmationUsage = "riido work delete <휴지통-항목-ID> --workspace <ID> (--dry-run | --version <미리보기-버전> [--status]) [--json]"

func (c contextIO) runDeletionConfirmation(raw []string) error {
	rid := contextcli.NewRequestID()
	args, err := c.parseArgs(raw, contextcli.ArgSpec{UseWorkspace: true, MaxPositionals: 1, Values: []string{"--version"}, Bools: []string{"--status", "--dry-run"}})
	if err != nil {
		return c.fail(wantsJSON(raw), rid, err)
	}
	if args.Help {
		fmt.Fprintln(c.stderr, deletionConfirmationUsage)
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
	digest, decodeErr := hex.DecodeString(version)
	if len(args.Positionals) != 1 || !workChangeID.MatchString(args.Positionals[0]) || !workChangeID.MatchString(args.Workspace) || decodeErr != nil || len(digest) != 32 || hex.EncodeToString(digest) != version {
		return c.fail(args.JSON, rid, contextcli.Fail(contextcli.CodeUsage, "delete-preview에서 확인한 대상과 버전이 필요합니다", deletionConfirmationUsage))
	}

	if c.environment().Mode == contextcli.ModeAgent {
		return c.fail(args.JSON, rid, contextcli.Fail(contextcli.CodeUnsupported, "영구 삭제는 개인 CLI에서 승인해야 합니다", deletionConfirmationUsage))
	}
	id := args.Positionals[0]
	session, e := c.openUserSession(args)
	if e != nil {
		return c.fail(args.JSON, rid, userAuthErrorFor(args, e))
	}
	ctx, cancel := context.WithTimeout(context.Background(), args.Timeout)
	defer cancel()
	completed, e := session.PermanentDeletionCompleted(ctx, args.Workspace, id, version)
	if e != nil {
		return c.fail(args.JSON, rid, userAuthErrorFor(args, e))
	}
	var address string
	var opened bool
	if !completed && !args.Bool("--status") {
		preview, e := session.PermanentDeletionPreview(ctx, args.Workspace, id, userapi.ActivityPagination{Page: "1", Limit: "1"}, version)
		if e != nil {
			return c.fail(args.JSON, rid, userAuthErrorFor(args, e))
		}
		if preview.OutsideTrash != 0 {
			return c.fail(args.JSON, rid, contextcli.Fail(contextcli.CodeConflict, fmt.Sprintf("휴지통 밖에 하위 항목 %d개가 있습니다", preview.OutsideTrash), "하위 항목을 먼저 정리한 뒤 delete-preview로 다시 확인하세요"))
		}
		address, opened, e = session.OpenDeletionConfirmation(ctx, args.Workspace, id, version, !args.NoInput && !args.JSON)
		if e != nil {
			return c.fail(args.JSON, rid, userAuthErrorFor(args, e))
		}
		if opened {
			fmt.Fprintln(c.stderr, "브라우저에서 삭제할 항목과 하위 항목을 확인하세요. 영구 삭제 결과를 기다립니다.")
			ticker := time.NewTicker(2 * time.Second)
			defer ticker.Stop()
			for !completed && ctx.Err() == nil {
				select {
				case <-ctx.Done():
				case <-ticker.C:
					completed, e = session.PermanentDeletionCompleted(ctx, args.Workspace, id, version)
					if e != nil && ctx.Err() == nil {
						return c.fail(args.JSON, rid, userAuthErrorFor(args, e))
					}
				}
			}
		}
	}
	result := struct {
		Completed       bool   `json:"completed"`
		ConfirmationURL string `json:"confirmationUrl,omitempty"`
	}{completed, address}
	if completed {
		result.ConfirmationURL = ""
	}
	return c.succeed(args.JSON, contextcli.NewEnvelope(rid, result), func(w io.Writer, _ any) {
		if completed {
			fmt.Fprintln(w, "영구 삭제가 완료됐습니다.")
			return
		}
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
