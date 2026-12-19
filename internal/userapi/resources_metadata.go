package userapi

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

const maxResourceMetadataBytes = 16 << 20

var ErrResourceMetadataTooLarge = errors.New("resource metadata requires manual byte paging")

// ResourceMetadataLimitError retains the already-authorized version so manual
// continuation never depends on another full context (or related meeting) read.
type ResourceMetadataLimitError struct {
	Version string
}

func (e *ResourceMetadataLimitError) Error() string { return ErrResourceMetadataTooLarge.Error() }
func (e *ResourceMetadataLimitError) Unwrap() error { return ErrResourceMetadataTooLarge }

func (r Reader) workMetadata(ctx context.Context, id, team string, first *ReadBodyPage) (workMetadata, error) {
	return r.workMetadataFor(ctx, id, team, first, nil)
}
func (r Reader) workMetadataFor(ctx context.Context, id, team string, first *ReadBodyPage, l *WorkLocator) (workMetadata, error) {
	var metadata workMetadata
	if !validDeferredPart(first, id, "component", "metadata", nil) {
		return metadata, ErrInvalidResponse
	}
	q := ReadBodyRequest{ComponentID: id, TeamID: team, Kind: "component", Part: "metadata", Version: first.Version, Limit: MaxReadBodyLimit}
	page := *first
	var raw strings.Builder
	for {
		if err := ctx.Err(); err != nil {
			return metadata, err
		}
		if page.Source != "riido_metadata" || page.Format != "json" {
			return metadata, ErrInvalidResponse
		}
		if len(page.Content) > maxResourceMetadataBytes-raw.Len() {
			return metadata, &ResourceMetadataLimitError{Version: first.Version}
		}
		raw.WriteString(page.Content)
		if *page.Complete {
			break
		}
		q.Offset = *page.NextOffset
		var next ReadBodyPage
		var err error
		if l == nil {
			next, err = r.Body(ctx, q)
		} else {
			var b ReadBodyPageV2
			b, err = r.BodyV2(ctx, *l, q)
			next = b.ReadBodyPage
		}
		if err != nil {
			return metadata, err
		}
		page = next
	}
	identity := []string{"riido-read-part.v1", "component", id, team, "metadata", "{}", "riido_metadata", "json", raw.String()}
	if l != nil {
		identity = append([]string{"riido-read-part.v2", l.WorkspaceID}, identity[1:]...)
	}
	canonical, err := json.Marshal(identity)
	if err != nil {
		return metadata, ErrInvalidResponse
	}
	if fmt.Sprintf("sha256:%x", sha256.Sum256(canonical)) != first.Version || json.Unmarshal([]byte(raw.String()), &metadata) != nil || metadata.Details == nil || metadata.Details.ID != id {
		return workMetadata{}, ErrInvalidResponse
	}
	return metadata, nil
}
