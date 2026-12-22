package userapi

import (
	"context"
	"encoding/hex"
	"regexp"
	"strconv"
)

type DeletionItem struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"`
	Title   string `json:"title"`
	InTrash bool   `json:"inTrash"`
}
type DeletionPreview struct {
	TargetID     string         `json:"targetId"`
	Version      string         `json:"version"`
	Total        int            `json:"total"`
	OutsideTrash int            `json:"outsideTrash"`
	Items        []DeletionItem `json:"items"`
}

func (r Reader) PermanentDeletionPreview(ctx context.Context, workspace, id string, page ActivityPagination, version string) (*DeletionPreview, error) {
	return r.deletionPreview(ctx, workspace, id, page, version, false)
}

// Only the preview resolves a work key. The confirmation and status paths
// continue to accept the immutable target ID and a specific version.
var TrashWorkKey = regexp.MustCompile(`^[A-Z][A-Z0-9_]{1,19}-[1-9][0-9]{0,18}$`)

func (r Reader) TrashWorkKeyPreview(ctx context.Context, workspace, key string, page ActivityPagination, version string) (*DeletionPreview, error) {
	return r.deletionPreview(ctx, workspace, key, page, version, true)
}

func (r Reader) deletionPreview(ctx context.Context, workspace, id string, page ActivityPagination, version string, byKey bool) (*DeletionPreview, error) {
	if !teamWorkID.MatchString(workspace) || !teamWorkID.MatchString(id) || byKey && !TrashWorkKey.MatchString(id) || !page.Valid() {
		return nil, ErrInvalidRequest
	}
	n, _ := strconv.Atoi(page.Page)
	limit, _ := strconv.Atoi(page.Limit)
	if version != "" {
		if b, e := hex.DecodeString(version); e != nil || len(b) != 32 {
			return nil, ErrInvalidRequest
		}
	}
	if n > 1 && version == "" {
		return nil, ErrInvalidRequest
	}
	query := `query RiidoCLIPermanentDeletionPreview($ws:String!,$id:String!,$page:Int!,$limit:Int!,$version:String){previewCLIPermanentDeletion(workspaceId:$ws,componentId:$id,page:$page,limit:$limit,version:$version){targetId version total outsideTrash items{id kind title inTrash}}}`
	if byKey {
		query = `query RiidoCLITrashKeyPreview($ws:String!,$id:String!,$page:Int!,$limit:Int!,$version:String){previewCLIPermanentDeletion:previewCLITrashWorkByKey(workspaceId:$ws,key:$id,page:$page,limit:$limit,version:$version){targetId version total outsideTrash items{id kind title inTrash}}}`
	}
	vars := map[string]any{"ws": workspace, "id": id, "page": n, "limit": limit}
	if version != "" {
		vars["version"] = version
	}
	var d struct {
		Preview *DeletionPreview `json:"previewCLIPermanentDeletion"`
	}
	if err := r.read(ctx, query, vars, &d); err != nil {
		return nil, err
	}
	p := d.Preview
	if p == nil || !teamWorkID.MatchString(p.TargetID) || !byKey && p.TargetID != id || p.Total < 1 || p.OutsideTrash < 0 || p.OutsideTrash >= p.Total || p.Items == nil ||
		len(p.Items) != min(limit, max(0, p.Total-(n-1)*limit)) || version != "" && version != p.Version {
		return nil, ErrInvalidResponse
	}
	if b, e := hex.DecodeString(p.Version); e != nil || len(b) != 32 {
		return nil, ErrInvalidResponse
	}
	if n == 1 && (p.Items[0].ID != p.TargetID || !p.Items[0].InTrash) {
		return nil, ErrInvalidResponse
	}
	seen := map[string]bool{}
	for _, item := range p.Items {
		if !teamWorkID.MatchString(item.ID) || seen[item.ID] || item.Kind == "" {
			return nil, ErrInvalidResponse
		}
		seen[item.ID] = true
	}
	return p, nil
}

func (r Reader) PermanentDeletionCompleted(ctx context.Context, workspace, id, version string) (bool, error) {
	bytes, err := hex.DecodeString(version)
	if !teamWorkID.MatchString(workspace) || !teamWorkID.MatchString(id) || err != nil || len(bytes) != 32 {
		return false, ErrInvalidRequest
	}
	const query = `query RiidoCLIDeletionCompleted($ws:String!,$id:String!,$version:String!){cliPermanentDeletionCompleted(workspaceId:$ws,componentId:$id,version:$version)}`
	var d struct {
		Completed *bool `json:"cliPermanentDeletionCompleted"`
	}
	if err := r.read(ctx, query, map[string]any{"ws": workspace, "id": id, "version": version}, &d); err != nil {
		return false, err
	}
	if d.Completed == nil {
		return false, ErrInvalidResponse
	}
	return *d.Completed, nil
}
