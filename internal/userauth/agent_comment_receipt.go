package userauth

import (
	"context"
	"encoding/json"
	"net/http"
)

type agentCommentReceiptKey struct{}

func WithAgentCommentReceipt(ctx context.Context) (context.Context, *CommentReceipt) {
	r := new(CommentReceipt)
	return context.WithValue(ctx, agentCommentReceiptKey{}, r), r
}

func requestAgentCommentReceipt(ctx context.Context, field string, payload map[string]any) *CommentReceipt {
	r, _ := ctx.Value(agentCommentReceiptKey{}).(*CommentReceipt)
	if r == nil || field != "requestCLIAgentWork" {
		return nil
	}
	*r = CommentReceipt{}
	payload["extensions"] = map[string]string{"riidoComment": "full"}
	return r
}

func (r *CommentReceipt) captureAgentComment(raw []byte, id string) {
	var envelope struct {
		Extensions struct {
			RiidoComment struct {
				ID              string
				Status          int
				ParentCommentID json.RawMessage
			}
		}
	}
	if json.Unmarshal(raw, &envelope) != nil {
		return
	}
	v := envelope.Extensions.RiidoComment
	// Agent requests always create a top-level comment. A missing field is not an explicit null.
	if id != "" && v.ID == id && v.Status == http.StatusCreated && string(v.ParentCommentID) == "null" {
		*r = CommentReceipt{ID: id, Status: v.Status}
	}
}
