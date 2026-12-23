package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"unicode/utf8"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/standalonecli"
	"github.com/teamswyg/riido-daemon/internal/userapi"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

func (c contextIO) runDocumentChange(cmd string, raw []string, usage string) error {
	id := contextcli.NewRequestID()
	spec := contextcli.ArgSpec{UseWorkspace: true, MaxPositionals: 1, Values: []string{"--kind", "--team-id", "--expected-revision", "--idempotency-key"}, Bools: []string{"--dry-run", "--confirm"}}
	if cmd == "edit" {
		spec.Values = append(spec.Values, "--resource-id", "--input-format", "--return-content", "--description", "--file")
		spec.Bools = append(spec.Bools, "--clear")
	} else {
		spec.Values = append(spec.Values, "--version-id")
	}
	a, e := c.parseArgs(raw, spec)
	if e != nil {
		return c.fail(wantsJSON(raw), id, e)
	}
	if a.Help {
		fmt.Fprintln(c.stderr, usage)
		return nil
	}
	if c.environment().Mode == contextcli.ModeAgent {
		return c.fail(a.JSON, id, contextcli.Fail(contextcli.CodeUnsupported, "문서 편집과 복원은 개인 CLI에서 지원합니다.", usage))
	}
	fail := func(message string) error {
		return c.fail(a.JSON, id, contextcli.Fail(contextcli.CodeUsage, message, usage))
	}
	q := userauth.DocumentChange{WorkspaceID: a.Workspace, TeamID: a.Value("--team-id"), Kind: a.Value("--kind"), ExpectedRevision: a.Value("--expected-revision"), Key: a.Value("--idempotency-key"), VersionID: a.Value("--version-id")}
	if len(a.Positionals) == 1 {
		q.DocumentID = a.Positionals[0]
	}
	if cmd == "edit" {
		if a.HasValue("--input-format") {
			v := a.Value("--input-format")
			q.InputFormat = &v
		}
		if a.HasValue("--return-content") && a.Value("--return-content") != "true" && a.Value("--return-content") != "false" {
			return fail("--return-content true 또는 false를 지정하세요.")
		}
		count := 0
		if a.HasValue("--description") {
			count++
		}
		if a.HasValue("--file") {
			count++
		}
		if a.Bool("--clear") {
			count++
		}
		if count != 1 {
			return fail("--description, --file, --clear 중 하나만 지정하세요.")
		}
		content := a.Value("--description")
		if a.HasValue("--file") {
			path := a.Value("--file")
			if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() || info.Size() > 1<<20 {
				return fail("1 MiB 이하의 일반 Markdown 파일을 지정하세요.")
			}
			file, err := os.Open(path)
			if err != nil {
				return fail("본문 파일을 열 수 없습니다.")
			}
			defer file.Close()
			data, err := io.ReadAll(io.LimitReader(file, (1<<20)+1))
			if err != nil || len(data) > 1<<20 {
				return fail("1 MiB 이하의 본문을 읽을 수 없습니다.")
			}
			content = string(data)
		}
		if !a.Bool("--clear") && strings.TrimSpace(content) == "" {
			return fail("본문을 비우려면 --clear를 사용하세요.")
		}
		q.Description = &content
	}
	resource := a.Value("--resource-id")
	if a.HasValue("--resource-id") {
		if len(a.Positionals) != 0 || resource == "" {
			return fail("문서 ID와 --resource-id 중 하나만 지정하세요.")
		}
		// Validate the locator and edit options before any network access.
		q.DocumentID = resource
	}
	confirm := a.Bool("--confirm")
	if !q.Valid() || q.Key != "" && !workRequestKey.MatchString(q.Key) || confirm && (a.Bool("--dry-run") || q.Key == "") {
		return fail("문서 종류와 ID, 현재 수정 버전, 실행 시 재시도 키를 확인하세요.")
	}
	ctx, cancel := context.WithTimeout(context.Background(), userWriteTimeout(a, true))
	defer cancel()
	var svc *standalonecli.Service
	var before userapi.DocumentBody
	var err error
	if confirm || resource != "" {
		svc, err = c.openUserSession(a)
		if err != nil {
			return c.fail(a.JSON, id, userAuthErrorFor(a, err))
		}
	}
	if resource != "" {
		before, err = svc.DocumentBody(ctx, q.TeamID, q.Kind, resource)
		if err != nil {
			return c.fail(a.JSON, id, userAuthErrorFor(a, err))
		}
		if before.Resource != resource || before.Team != q.TeamID || before.Kind != q.Kind || before.DocumentID == "" {
			return c.fail(a.JSON, id, userAuthErrorFor(a, userapi.ErrInvalidResponse))
		}
		q.DocumentID = before.DocumentID
		if !q.Valid() {
			return c.fail(a.JSON, id, userAuthErrorFor(a, userapi.ErrInvalidResponse))
		}
		// A retry with an identical key must reach the server's idempotency check.
		if !confirm && before.Revision != q.ExpectedRevision {
			return c.fail(a.JSON, id, contextcli.Fail(contextcli.CodeConflict, "문서 수정 버전이 변경됐습니다.", "document get으로 최신 내용을 확인하세요."))
		}
	}
	result := map[string]any{"mode": "user", "completed": false, "document_id": q.DocumentID, "workspace_id": q.WorkspaceID, "team_id": q.TeamID, "kind": q.Kind, "action": cmd, "expected_revision": q.ExpectedRevision}
	if resource != "" {
		result["resource_id"] = resource
	}
	if q.Description != nil {
		result["bytes"] = len(*q.Description)
		result["clear"] = a.Bool("--clear")
	} else {
		result["version_id"] = q.VersionID
	}
	if !confirm {
		return c.succeed(a.JSON, contextcli.NewEnvelope(id, result), func(w io.Writer, _ any) {
			fmt.Fprintf(w, "미리보기 · 워크스페이스 %s · 팀 %s · 문서 %s\n", q.WorkspaceID, q.TeamID, q.DocumentID)
			switch {
			case q.Description == nil:
				fmt.Fprintf(w, "저장 버전 %s의 본문으로 복원합니다.\n", q.VersionID)
			case a.Bool("--clear"):
				fmt.Fprintln(w, "본문을 비웁니다.")
			default:
				fmt.Fprintf(w, "기존 본문을 새 내용(%d바이트)으로 교체합니다.\n", len(*q.Description))
			}
			fmt.Fprintln(w, "실행하려면 --confirm --idempotency-key <KEY>를 지정하세요.")
		})
	}
	var receipt *userauth.DocumentReceipt
	full := a.Value("--return-content") == "true"
	if cmd == "edit" {
		if full && resource == "" {
			before = readEditBody(ctx, svc, q)
		}
		ctx, receipt = userauth.WithDocumentReceipt(ctx, full)
	}
	if _, err = svc.ChangeDocument(ctx, q); err != nil {
		return c.fail(a.JSON, id, documentChangeError(a, err))
	}
	result["completed"] = true
	if cmd == "edit" && !receipt.AddTo(result) {
		after := readEditBody(ctx, svc, q)
		editReceipt(result, q, before, after, full)
	}
	return c.succeed(a.JSON, contextcli.NewEnvelope(id, result), func(w io.Writer, _ any) { fmt.Fprintf(w, "문서 %s의 본문을 저장했습니다.\n", q.DocumentID) })
}

func documentChangeError(args contextcli.Args, err error) *contextcli.CLIError {
	var apiErr *userauth.Error
	if errors.As(err, &apiErr) {
		switch apiErr.Code {
		case "WORK_CHANGE_CONFLICT":
			return contextcli.Fail(contextcli.CodeConflict, "문서가 변경됐거나 요청 키가 다른 내용에 사용됐습니다.", "riido document get으로 최신 본문과 revision을 확인한 뒤 변경 내용을 다시 검토하세요.")
		case "WORK_CHANGE_DENIED":
			return contextcli.Fail(contextcli.CodePermissionDenied, "문서를 변경할 권한이 없습니다.", "로그인 계정과 워크스페이스, 팀의 문서 접근 권한을 확인하세요.")
		case "WORK_CHANGE_INVALID":
			return contextcli.Fail(contextcli.CodeUsage, "문서 변경 요청이 올바르지 않습니다.", "문서 종류와 ID, 본문 또는 복원할 버전을 확인하세요.")
		case "WORK_CHANGE_UNCONFIRMED":
			return contextcli.Fail(contextcli.CodeUnavailable, "문서 저장 결과를 확인할 수 없습니다.", "동일한 입력과 --idempotency-key로 재시도하세요.")
		}
	}
	return userAuthErrorFor(args, err)
}

// The mutation acknowledges the document ID. Read the latest projection under
// normal read permissions. Failure here must never trigger a second write.
func readEditBody(ctx context.Context, svc *standalonecli.Service, q userauth.DocumentChange) userapi.DocumentBody {
	h, err := svc.DocumentHistory(ctx, userapi.DocumentHistoryRequest{Workspace: q.WorkspaceID, Team: q.TeamID, Document: q.DocumentID, Page: 1, Limit: 1})
	if err != nil || h.ResourceID == "" {
		return userapi.DocumentBody{}
	}
	b, err := svc.DocumentBody(ctx, q.TeamID, q.Kind, h.ResourceID)
	if err != nil || b.DocumentID != q.DocumentID {
		return userapi.DocumentBody{}
	}
	return b
}

func editReceipt(result map[string]any, q userauth.DocumentChange, before, after userapi.DocumentBody, include bool) {
	if after.Content == nil || after.DocumentID != q.DocumentID || after.Resource == "" || after.Revision == "" {
		result["warning"] = "저장 후 최신 본문을 확인할 수 없습니다. document get으로 재조회하세요."
		return
	}
	add := func(key, value string) {
		result[key+"_chars"] = utf8.RuneCountInString(value)
		result[key+"_sha256"] = fmt.Sprintf("%x", sha256.Sum256([]byte(value)))
		if include {
			result[key] = value
		}
	}
	result["revision"] = after.Revision
	result["revision_source"] = "readback"
	result["resource_id"] = after.Resource
	add("content", *after.Content)
	// A replay or a changed document can make the pre-read newer than the
	// caller's revision. Never advertise that body as the previous version.
	if before.Content != nil && before.DocumentID == after.DocumentID && before.Resource == after.Resource && before.Revision == q.ExpectedRevision {
		add("previous_content", *before.Content)
	} else if include {
		result["warning"] = "요청한 리비전의 이전 본문은 확인할 수 없습니다. 문서 이력을 확인하세요."
	}
}

func validContentReturn(args contextcli.Args, body *string) bool {
	return !args.HasValue("--return-content") || body != nil && (args.Value("--return-content") == "true" || args.Value("--return-content") == "false")
}
