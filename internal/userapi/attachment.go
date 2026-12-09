package userapi

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

// Attachment carries printable metadata only. A presigned URL never enters an
// envelope, an authenticated request, or a transport error returned to the CLI.
type Attachment struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Size int64  `json:"size"`
}

type downloadFile struct {
	ID   string `json:"id"`
	Name string `json:"fileName"`
	Size *int64 `json:"fileSize"`
	URL  string `json:"downloadUrl"`
}

var (
	s3Host    = regexp.MustCompile(`^(?:[a-z0-9][a-z0-9.-]*\.)?s3(?:[.-][a-z0-9-]+)?\.amazonaws\.com$`)
	hexDigest = regexp.MustCompile(`^[a-fA-F0-9]{64}$`)
)

func signedAttachmentURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Host != u.Hostname() || u.Fragment != "" || !s3Host.MatchString(u.Host) || u.Path == "" || u.Path == "/" {
		return false
	}
	q, err := url.ParseQuery(u.RawQuery)
	return err == nil && q.Get("X-Amz-Algorithm") == "AWS4-HMAC-SHA256" && len(q["X-Amz-Signature"]) == 1 && hexDigest.MatchString(q.Get("X-Amz-Signature")) && q.Get("X-Amz-Credential") != ""
}

func (r Reader) DownloadAttachment(ctx context.Context, work, team, fileID string, dest io.Writer) (Attachment, error) {
	if !ValidThreadReadID(work) || !ValidThreadReadID(team) || !ValidThreadReadID(fileID) || dest == nil {
		return Attachment{}, ErrInvalidRequest
	}
	const query = `query RiidoCLIAttachment($work:String!,$team:String!,$file:String!){getCLIAttachment(componentId:$work,teamId:$team,fileId:$file,download:true){id fileName fileSize downloadUrl}}`
	var data struct {
		File *downloadFile `json:"getCLIAttachment"`
	}
	if err := r.read(ctx, query, map[string]string{"work": work, "team": team, "file": fileID}, &data); err != nil {
		return Attachment{}, err
	}
	match := data.File
	if match == nil || match.ID != fileID {
		return Attachment{}, ErrInvalidResponse
	}
	return fetchAttachment(ctx, match, dest, attachmentTransport)
}

var attachmentTransport = &http.Transport{DisableCompression: true, DisableKeepAlives: true}

func fetchAttachment(ctx context.Context, f *downloadFile, dest io.Writer, transport http.RoundTripper) (Attachment, error) {
	if f.Size == nil || *f.Size < 0 || *f.Size > 2147483647 || strings.TrimSpace(f.Name) == "" || !signedAttachmentURL(f.URL) {
		return Attachment{}, ErrInvalidResponse
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, f.URL, nil)
	if err != nil {
		return Attachment{}, ErrInvalidResponse
	}
	client := http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return Attachment{}, ctx.Err()
		}
		return Attachment{}, ErrUnavailable
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusForbidden || res.StatusCode == http.StatusUnauthorized {
		return Attachment{}, ErrPermission
	}
	if res.StatusCode == http.StatusNotFound {
		return Attachment{}, ErrNotFound
	}
	if res.StatusCode != http.StatusOK || res.ContentLength >= 0 && res.ContentLength != *f.Size {
		return Attachment{}, ErrInvalidResponse
	}
	n, err := io.Copy(dest, io.LimitReader(res.Body, *f.Size+1))
	if ctx.Err() != nil {
		return Attachment{}, ctx.Err()
	}
	if err != nil || n != *f.Size {
		if errors.Is(err, context.Canceled) {
			return Attachment{}, context.Canceled
		}
		return Attachment{}, ErrUnavailable
	}
	return Attachment{ID: f.ID, Name: f.Name, Size: n}, nil
}

type AttachmentPreview struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Name      string `json:"fileName"`
	Size      int64  `json:"fileSize"`
	Version   string `json:"version"`
	Completed bool   `json:"completed"`
	Work      string `json:"workId"`
	Team      string `json:"teamId"`
}

func (r Reader) AttachmentPreview(ctx context.Context, work, team, fileID, version string) (AttachmentPreview, error) {
	if !ValidThreadReadID(work) || !ValidThreadReadID(team) || !ValidThreadReadID(fileID) || version != "" && !hexDigest.MatchString(version) {
		return AttachmentPreview{}, ErrInvalidRequest
	}
	const query = `query RiidoCLIAttachmentPreview($work:String!,$team:String!,$file:String!,$version:String){getCLIAttachment(componentId:$work,teamId:$team,fileId:$file,version:$version,download:false){id title fileName fileSize version completed}}`
	vars := map[string]string{"work": work, "team": team, "file": fileID}
	if version != "" {
		vars["version"] = version
	}
	var data struct {
		File *AttachmentPreview `json:"getCLIAttachment"`
	}
	if err := r.read(ctx, query, vars, &data); err != nil {
		return AttachmentPreview{}, err
	}
	f := data.File
	if f == nil || f.ID != fileID || !hexDigest.MatchString(f.Version) || version != "" && f.Version != version || f.Completed && version == "" || !f.Completed && (f.Name == "" || f.Size < 0) {
		return AttachmentPreview{}, ErrInvalidResponse
	}
	f.Work, f.Team = work, team
	return *f, nil
}
