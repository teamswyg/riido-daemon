package userauth

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"math"
	"mime"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"time"
)

type WorkMaterial struct {
	Action            string `json:"action"`
	WorkspaceID       string `json:"workspaceId"`
	TeamID            string `json:"teamId"`
	ComponentID       string `json:"componentId"`
	ExpectedUpdatedAt string `json:"expectedUpdatedAt"`
	ExpectedUserID    string `json:"expectedUserId"`
	ParentGrantID     string `json:"parentGrantId"`
	Key               string `json:"idempotencyKey"`
	URL               string `json:"url,omitempty"`
	Title             string `json:"title,omitempty"`
	LinkID            string `json:"linkId,omitempty"`
}

type MaterialUpload struct {
	Name, MimeType string
	Size           int64
	Reader         io.ReaderAt
}

func (c *Client) SubmitWorkMaterial(ctx context.Context, grant Credential, q WorkMaterial, file *MaterialUpload) (string, error) {
	const field = "applyCLIWorkMaterial"
	const op = "mutation CLIWorkMaterial($input:CLIWorkMaterialInput!,$file:Upload){applyCLIWorkMaterial(input:$input,file:$file)}"
	if !c.validChangeGrant(grant, WorkMaterialsScope) || (q.Action == "UPLOAD") != (file != nil) {
		return "", failure("UNSAFE_REQUEST")
	}
	if file == nil {
		return c.submitPlanningOrWorkChange(ctx, grant, WorkMaterialsScope, op, field, q, &q.ComponentID)
	}
	if file.Reader == nil || file.Size < 0 || file.Size > math.MaxInt32 {
		return "", failure("UNSAFE_REQUEST")
	}
	ops, err := json.Marshal(map[string]any{"query": op, "variables": map[string]any{"input": q, "file": nil}})
	if err != nil {
		return "", err
	}
	var frame bytes.Buffer
	parts := multipart.NewWriter(&frame)
	if err = parts.WriteField("operations", string(ops)); err != nil {
		return "", err
	}
	if err = parts.WriteField("map", `{"0":["variables.file"]}`); err != nil {
		return "", err
	}
	headers := textproto.MIMEHeader{}
	// MIME parameter encoding preserves spaces and Unicode in the selected filename.
	headers.Set("Content-Disposition", mime.FormatMediaType("form-data", map[string]string{"name": "0", "filename": file.Name}))
	headers.Set("Content-Type", file.MimeType)
	if _, err = parts.CreatePart(headers); err != nil {
		return "", err
	}
	endHeader := frame.Len()
	if err = parts.Close(); err != nil {
		return "", err
	}
	body := io.MultiReader(bytes.NewReader(frame.Bytes()[:endHeader]), io.NewSectionReader(file.Reader, 0, file.Size), bytes.NewReader(frame.Bytes()[endHeader:]))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.config.Resource+"/graphql", body)
	if err != nil {
		return "", failure("UNSAFE_REQUEST")
	}
	req.ContentLength = int64(frame.Len()) + file.Size
	if req.ContentLength > math.MaxInt32 {
		return "", failure("WORK_CHANGE_INVALID")
	}
	req.Header.Set("Content-Type", parts.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+grant.AccessToken)
	// A multipart transfer can outlast the small JSON request timeout. Honor
	// the CLI operation deadline and any explicitly configured HTTP timeout.
	timeout := c.http.Timeout
	if deadline, ok := ctx.Deadline(); ok && (c.config.HTTPClient == nil || c.config.HTTPClient.Timeout == 0) {
		timeout = time.Until(deadline)
	}
	raw, status, err := c.doSessionWrite(req, 16<<10, timeout)
	return changeResult(raw, status, err, field, &q.ComponentID)
}
