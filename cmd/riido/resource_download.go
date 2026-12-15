package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/userapi"
)

const resourceDownloadUsage = "riido resource download --work <KEY|ID> --file-id <ID> --output <PATH> [--team-id <ID>] [--workspace <ID>] [--overwrite] [--json]"

var errSaveAttachment = errors.New("cannot save attachment")

// Stage beside the requested output. Linking is an atomic no-replace operation,
// even if another process creates the target while the download is in progress.
func saveAttachment(ctx context.Context, path string, overwrite bool, download func(io.Writer) (userapi.Attachment, error)) (userapi.Attachment, error) {
	var empty userapi.Attachment
	check := func() error {
		info, err := os.Lstat(path)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil || !info.Mode().IsRegular() {
			return errSaveAttachment
		}
		if !overwrite {
			return os.ErrExist
		}
		return nil
	}
	if err := check(); err != nil {
		return empty, err
	}
	if err := ctx.Err(); err != nil {
		return empty, err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".riido-download-*")
	if err != nil {
		return empty, errSaveAttachment
	}
	defer os.Remove(f.Name())
	meta, err := download(f)
	closeErr := f.Close()
	if err != nil {
		return empty, err
	}
	if closeErr != nil {
		return empty, errSaveAttachment
	}
	if err := check(); err != nil {
		return empty, err
	}
	if err := ctx.Err(); err != nil {
		return empty, err
	}
	if overwrite {
		err = os.Rename(f.Name(), path)
	} else {
		err = os.Link(f.Name(), path)
	}
	if errors.Is(err, os.ErrExist) {
		return empty, os.ErrExist
	}
	if err != nil {
		return empty, errSaveAttachment
	}
	return meta, nil
}

func (c contextIO) runResourceDownload(raw []string) error {
	id := contextcli.NewRequestID()
	a, e := c.parseUserWorkArgs(raw, contextcli.ArgSpec{Values: []string{"--work", "--team-id", "--file-id", "--output"}, Bools: []string{"--overwrite"}}, true)
	if e != nil {
		return c.fail(wantsJSON(raw), id, e)
	}
	if a.Help {
		fmt.Fprintln(c.stderr, resourceDownloadUsage)
		return nil
	}
	if c.environment().Mode == contextcli.ModeAgent {
		return c.fail(a.JSON, id, contextcli.Fail(contextcli.CodeUnsupported, "개인 CLI에서 첨부 파일을 저장하세요.", resourceDownloadUsage))
	}
	fileID, path := a.Value("--file-id"), a.Value("--output")
	if !userapi.ValidThreadReadID(fileID) || strings.TrimSpace(path) == "" || path == "-" || a.Value("--work") == "" {
		return c.fail(a.JSON, id, contextcli.Fail(contextcli.CodeUsage, "작업, 첨부 파일 ID와 저장할 파일 경로를 지정하세요.", resourceDownloadUsage))
	}
	work, team, e := userWorkTarget(a, a.Value("--work"))
	if e != nil {
		return c.fail(a.JSON, id, e)
	}
	// Let saveAttachment finish its deferred cleanup on terminal cancellation.
	parent, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(parent, a.Timeout)
	defer cancel()
	meta, err := saveAttachment(ctx, path, a.Bool("--overwrite"), func(w io.Writer) (userapi.Attachment, error) {
		svc, err := c.openUserSession(a)
		if err != nil {
			return userapi.Attachment{}, err
		}
		return svc.DownloadAttachment(ctx, work, team, a.Workspace, fileID, w)
	})
	if errors.Is(err, os.ErrExist) {
		return c.fail(a.JSON, id, contextcli.Fail(contextcli.CodeConflict, "같은 이름의 파일이 있습니다.", "다른 경로를 고르거나 기존 파일을 교체하려면 --overwrite를 지정하세요."))
	}
	if errors.Is(err, errSaveAttachment) {
		return c.fail(a.JSON, id, contextcli.Fail(contextcli.CodeUnavailable, "첨부 파일을 저장할 수 없습니다.", "저장할 파일 경로와 쓰기 권한을 확인하세요."))
	}
	if err != nil {
		return c.fail(a.JSON, id, userAuthErrorFor(a, err))
	}
	return c.succeed(a.JSON, contextcli.NewEnvelope(id, map[string]any{"mode": "user", "file": meta, "path": path}), func(w io.Writer, _ any) {
		fmt.Fprintf(w, "%q 저장 완료 · %d바이트 · %q\n", meta.Name, meta.Size, path)
	})
}
