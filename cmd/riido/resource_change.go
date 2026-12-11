package main

import (
	"context"
	"fmt"
	"io"
	"math"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

const (
	resourceChangeTarget    = " --work <KEY|ID> --workspace <ID> --team-id <ID> [--idempotency-key <KEY>] [--dry-run] [--json]"
	resourceAddLinkUsage    = "riido resource add-link --url <URL> [--title <TITLE>]" + resourceChangeTarget
	resourceRemoveLinkUsage = "riido resource remove-link --link-id <ID>" + resourceChangeTarget
	resourceUploadUsage     = "riido resource upload --file <PATH>" + resourceChangeTarget
)

func (c contextIO) runResourceChange(action string, raw []string) error {
	id := contextcli.NewRequestID()
	values := []string{"--work", "--team-id", "--idempotency-key"}
	var usage string
	switch action {
	case "ADD_LINK":
		usage = resourceAddLinkUsage
		values = append(values, "--url", "--title")
	case "REMOVE_LINK":
		usage = resourceRemoveLinkUsage
		values = append(values, "--link-id")
	case "UPLOAD":
		usage = resourceUploadUsage
		values = append(values, "--file")
	}
	args, cliErr := c.parseArgs(raw, contextcli.ArgSpec{UseWorkspace: true, Values: values, UniqueValues: values, Bools: []string{"--dry-run"}})
	if cliErr != nil {
		return c.fail(wantsJSON(raw), id, cliErr)
	}
	if args.Help {
		fmt.Fprintln(c.stderr, usage)
		return nil
	}
	fail := func(message string) error {
		return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodeUsage, message, usage))
	}
	if c.environment().Mode == contextcli.ModeAgent {
		return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodeUnsupported, "개인 CLI에서 작업 자료를 변경하세요.", usage))
	}
	q := userauth.WorkMaterial{Action: action, WorkspaceID: args.Workspace, TeamID: args.Value("--team-id"), Key: id, URL: args.Value("--url"), Title: args.Value("--title"), LinkID: args.Value("--link-id")}
	if args.HasValue("--idempotency-key") {
		q.Key = args.Value("--idempotency-key")
	}
	if !workChangeID.MatchString(q.WorkspaceID) || !workChangeID.MatchString(q.TeamID) || !workRequestKey.MatchString(q.Key) || !args.HasValue("--work") {
		return fail("작업, 워크스페이스, 팀과 요청 키를 확인하세요.")
	}
	ref, cliErr := workChangeReference(args, args.Value("--work"))
	if cliErr != nil {
		return c.fail(args.JSON, id, cliErr)
	}
	plan := map[string]any{"action": action, "work": ref.Reference, "workspaceId": q.WorkspaceID, "teamId": q.TeamID, "dryRun": true}
	var upload *userauth.MaterialUpload
	switch action {
	case "ADD_LINK":
		u, err := url.Parse(q.URL)
		if err != nil || u.Scheme != "https" && u.Scheme != "http" || u.Hostname() == "" || u.User != nil || len(q.URL) > 8192 || args.HasValue("--title") && (strings.TrimSpace(q.Title) == "" || len(q.Title) > 4096) {
			return fail("웹 링크 주소와 표시할 이름을 확인하세요.")
		}
		plan["url"] = q.URL
		if q.Title != "" {
			plan["title"] = q.Title
		}
	case "REMOVE_LINK":
		if !workChangeID.MatchString(q.LinkID) {
			return fail("자료 목록에서 제거할 링크 ID를 지정하세요.")
		}
		plan["linkId"] = q.LinkID
	case "UPLOAD":
		path := args.Value("--file")
		f, err := openMaterialFile(path)
		if err != nil {
			return fail("읽을 수 있는 일반 파일을 지정하세요.")
		}
		defer f.Close()
		info, err := f.Stat()
		if err != nil || !info.Mode().IsRegular() || info.Size() > math.MaxInt32 {
			return fail("첨부할 파일의 종류와 크기를 확인하세요.")
		}
		name := filepath.Base(path)
		if strings.TrimSpace(name) == "" || strings.ContainsAny(name, "/\\") || strings.IndexFunc(name, unicode.IsControl) >= 0 {
			return fail("첨부 파일의 이름을 확인하세요.")
		}
		mimeType := mime.TypeByExtension(filepath.Ext(name))
		if mimeType == "" {
			var prefix [512]byte
			n, err := f.ReadAt(prefix[:], 0)
			if err != nil && err != io.EOF {
				return fail("첨부할 파일을 읽을 수 없습니다.")
			}
			mimeType = http.DetectContentType(prefix[:n])
		}
		upload = &userauth.MaterialUpload{Name: name, MimeType: mimeType, Size: info.Size(), Reader: f}
		plan["fileName"], plan["fileSize"] = name, info.Size()
	}
	if args.Bool("--dry-run") {
		return c.succeed(args.JSON, contextcli.NewEnvelope(id, plan), func(w io.Writer, _ any) {
			var detail string
			switch action {
			case "ADD_LINK":
				detail = q.URL
			case "REMOVE_LINK":
				detail = q.LinkID
			case "UPLOAD":
				detail = upload.Name
			}
			fmt.Fprintf(w, "%s · %s · %s\n", ref.Reference, action, detail)
		})
	}
	svc, err := c.openUserSession(args)
	if err != nil {
		return c.fail(args.JSON, id, userAuthErrorFor(args, err))
	}
	timeout := args.Timeout
	if !args.HasValue("--timeout") {
		timeout = 5 * time.Minute
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	result, err := svc.ChangeWorkMaterial(ctx, q, ref, upload)
	return c.finishWorkChange(id, args, usage, q.WorkspaceID, q.TeamID, q.Key, result, err)
}

func openMaterialFile(path string) (*os.File, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, os.ErrInvalid
	}
	return os.Open(path)
}
