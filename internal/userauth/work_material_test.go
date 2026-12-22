package userauth

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestWorkMaterialUploadSendsSelectedFile(t *testing.T) {
	data := []byte{0, 255, 1, 2, 127}
	q := WorkMaterial{Action: "UPLOAD", WorkspaceID: "workspace", TeamID: "team", ComponentID: "task", Key: "retry"}
	c := &Client{config: Config{Resource: "https://fixture.invalid", Scopes: []string{WorkMaterialsScope}}, http: &http.Client{Transport: sessionRoundTrip(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != "/graphql" || r.Header.Get("Authorization") != "Bearer approved" {
			t.Fatal("incorrect endpoint or grant")
		}
		raw, err := io.ReadAll(r.Body)
		if err != nil || int64(len(raw)) != r.ContentLength {
			t.Fatal("incomplete upload")
		}
		r.Body = io.NopCloser(bytes.NewReader(raw))
		if err = r.ParseMultipartForm(1 << 20); err != nil {
			t.Fatal(err)
		}
		var op struct {
			Query     string
			Variables struct {
				Input WorkMaterial
				File  any
			}
		}
		if err = json.Unmarshal([]byte(r.FormValue("operations")), &op); err != nil || op.Variables.Input != q || op.Variables.File != nil || !strings.Contains(op.Query, "applyCLIWorkMaterial(") || r.FormValue("map") != `{"0":["variables.file"]}` {
			t.Fatal("incorrect operation or selected task")
		}
		f, header, err := r.FormFile("0")
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		contents, err := io.ReadAll(f)
		if err != nil || !bytes.Equal(contents, data) || header.Filename != "한글 파일.bin" || header.Header.Get("Content-Type") != "application/octet-stream" {
			t.Fatal("file metadata or bytes changed")
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"data":{"applyCLIWorkMaterial":"task"}}`))}, nil
	})}}
	grant := Credential{Scope: WorkMaterialsScope, TokenType: "Bearer", AccessToken: "approved"}
	file := &MaterialUpload{Name: "한글 파일.bin", MimeType: "application/octet-stream", Size: int64(len(data)), Reader: bytes.NewReader(data)}
	got, err := c.SubmitWorkMaterial(t.Context(), grant, q, file)
	if got != "task" || err != nil {
		t.Fatalf("upload reply %q %v", got, err)
	}
	grant.Scope = WorkManageScope
	if _, err = c.SubmitWorkMaterial(t.Context(), grant, q, file); err == nil {
		t.Fatal("accepted different permission")
	}
}

func TestWorkMaterialValidatesSavedTask(t *testing.T) {
	send := func(ctx context.Context, c *Client, g Credential) (string, error) {
		return c.SubmitWorkMaterial(ctx, g, WorkMaterial{Action: "REMOVE_LINK", ComponentID: "task", LinkID: "link"}, nil)
	}
	checkChangeReply(t, WorkMaterialsScope, "applyCLIWorkMaterial", send, "other", "", "WORK_CHANGE_UNCONFIRMED")
}
