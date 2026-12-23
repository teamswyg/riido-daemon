package standalonecli

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/teamswyg/riido-daemon/internal/userapi"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

const MaxWorkBatchSize = 25

type WorkBatchRequest struct {
	Deltas BatchDeltas

	Changes                          userauth.WorkFields
	WorkspaceID, TeamID, Action, Key string
	Targets                          []string
}

type WorkBatchItem struct {
	ComponentPriorityID  string               `json:"component_priority_id,omitempty"`
	Score                *float64             `json:"score,omitempty"`
	Archived             *bool                `json:"archived,omitempty"`
	ComponentType        string               `json:"component_type,omitempty"`
	ComponentDataWarning string               `json:"componentDataWarning,omitempty"`
	Results              []map[string]any     `json:"results,omitempty"`
	Success              *bool                `json:"success,omitempty"`
	RelationDataWarning  string               `json:"relationDataWarning,omitempty"`
	Effective            *userauth.WorkFields `json:"effectiveChanges,omitempty"`

	Before     string `json:"before,omitempty"`
	After      string `json:"after,omitempty"`
	Action     string `json:"action"`
	ID         string `json:"id"`
	Key        string `json:"key"`
	UpdatedAt  string `json:"updatedAt"`
	RequestKey string `json:"idempotencyKey"`
	Status     string `json:"status"`
	Code       string `json:"code,omitempty"`
}

type WorkBatchResult struct {
	Changes      *BatchChanges   `json:"changes,omitempty"`
	WorkspaceID  string          `json:"workspaceId"`
	TeamID       string          `json:"teamId"`
	Action       string          `json:"action"`
	Count        int             `json:"count"`
	Items        []WorkBatchItem `json:"items"`
	Confirmation string          `json:"confirmation,omitempty"`
	DryRun       bool            `json:"dryRun"`
}

func batchDigest(parts ...string) string {
	// IDs, request keys and encoded JSON contain no raw NUL bytes.
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(sum[:])
}

// Resolve every reference and check earlier receipts before requesting write access.
// Only a fresh preview can authorize a different set of versions or a different login.
func (s *Service) WorkBatch(ctx context.Context, q WorkBatchRequest, confirmation string) (WorkBatchResult, error) {
	var empty WorkBatchResult
	switch q.Action {
	case "START", "DONE", "ARCHIVE", "RESTORE":
		if !q.Deltas.Empty() || q.Changes != (userauth.WorkFields{}) {
			return empty, userapi.ErrInvalidRequest
		}
	case "UPDATE":
		f := q.Changes
		if !q.Deltas.Valid(f) || (!f.HasAssignments() && f.PriorityID == nil && q.Deltas.Empty()) || (f.PriorityID == nil) != (f.PriorityScore == nil) || f != (userauth.WorkFields{MemberIDs: f.MemberIDs, LabelIDs: f.LabelIDs, AddMember: f.AddMember, RemoveMember: f.RemoveMember, AddLabel: f.AddLabel, RemoveLabel: f.RemoveLabel, PriorityID: f.PriorityID, PriorityScore: f.PriorityScore}) {
			return empty, userapi.ErrInvalidRequest
		}

	default:
		return empty, userapi.ErrInvalidRequest
	}
	if len(q.Targets) == 0 || len(q.Targets) > MaxWorkBatchSize || q.Key == "" || q.TeamID == "" || q.WorkspaceID == "" {
		return empty, userapi.ErrInvalidRequest
	}
	result := WorkBatchResult{WorkspaceID: q.WorkspaceID, TeamID: q.TeamID, Action: q.Action, Count: len(q.Targets), DryRun: confirmation == ""}
	if q.Action == "UPDATE" {
		result.Changes = &BatchChanges{WorkFields: q.Changes, BatchDeltas: q.Deltas}
	}
	change := userauth.WorkChange{WorkFields: q.Changes, WorkspaceID: q.WorkspaceID, TeamID: q.TeamID, Action: q.Action}
	original := q
	err := s.manager.WithReadSession(ctx, func(client userauth.SessionReadClient) error {
		r := userapi.Reader{Endpoint: s.reader.Endpoint, Client: client}
		actor, err := r.Whoami(ctx)
		if err != nil {
			return err
		}
		change.ExpectedUserID = actor.ID
		change.ParentGrantID, err = client.ReadGrantID()
		if err != nil {
			return err
		}
		var aliases map[string]string
		if original.Action == "UPDATE" {
			q = original
			if err := resolveWorkSelections(ctx, r, q.WorkspaceID, q.TeamID, &q.Changes); err != nil {
				return err
			}
			q.Deltas, aliases, err = q.Deltas.resolve(ctx, r, q.WorkspaceID, q.TeamID)
			if err != nil {
				return err
			}
			change.WorkFields = q.Changes
			// Bind both receipts and approval to the selected IDs, even on session retry.
			payload, err := json.Marshal(BatchChanges{WorkFields: q.Changes, BatchDeltas: q.Deltas})
			if err != nil {
				return userapi.ErrInvalidRequest
			}
			q.Key = batchDigest("riido-batch-attributes-v1", original.Key, string(payload))
		}
		seen := make(map[string]bool)
		result.Items = nil
		for i, ref := range q.Targets {
			item, err := q.resolve(ctx, r, ref, aliases)
			if err != nil || seen[item.ID] {
				code := "PREFLIGHT_FAILED"
				if item.Status == "blocked" {
					code = item.Code
				}
				if err == nil {
					code = "DUPLICATE_TARGET"
					err = userapi.ErrInvalidRequest
				}
				for j, target := range q.Targets[i:] {
					failed := WorkBatchItem{Action: q.Action, Key: target, Status: "not_attempted"}
					if j == 0 {
						if item.Status == "blocked" {
							failed = item
						} else {
							failed.Status, failed.Code = "failed", code
						}
					}
					result.Items = append(result.Items, failed)
				}
				return err
			}
			seen[item.ID] = true
			result.Items = append(result.Items, item)
		}
		return nil
	})
	if err != nil {
		if len(result.Items) > 0 {
			result.markUnattempted()
			return result, err
		}
		return empty, err
	}
	encoded, err := json.Marshal(result.Items)
	if err != nil {
		return empty, err
	}
	version := batchDigest("riido-batch-v1", q.WorkspaceID, q.TeamID, change.ExpectedUserID, change.ParentGrantID, q.Action, q.Key, string(encoded))
	if result.DryRun {
		result.Confirmation = version
		return result, nil
	}
	if confirmation != version {
		return empty, userapi.ErrConflict
	}
	for _, item := range result.Items {
		if item.Status == "pending" {
			// Repeated selectors are expanded into per-task replacement lists.
			// Authorize the same fields that SubmitWorkChange will send.
			err = s.withWriteApproval(ctx, item.effectiveChange(change).Scope(), q.WorkspaceID, change.ParentGrantID, func(c *userauth.Client, g userauth.Credential) error {
				return result.apply(ctx, c, g, change)
			})
			break
		}
	}
	if err != nil {
		result.markUnattempted()
	}
	return result, err
}

func (result *WorkBatchResult) markUnattempted() {
	for i := range result.Items {
		if result.Items[i].Status == "pending" {
			result.Items[i].Status = "not_attempted"
		}
	}
}

func (q WorkBatchRequest) resolve(ctx context.Context, r userapi.Reader, ref string, aliases map[string]string) (WorkBatchItem, error) {
	var empty WorkBatchItem
	t, err := r.ResolveWorkReference(ctx, userapi.WorkReferenceRequest{Reference: ref, WorkspaceID: q.WorkspaceID, TeamID: q.TeamID, LocatorVersion: 2, IncludeVersion: true})
	if err != nil {
		return empty, err
	}
	if t.TeamID == nil || *t.TeamID != q.TeamID || (t.ComponentType != "task" && t.ComponentType != "subtask") {
		return empty, userapi.ErrInvalidRequest
	}
	if _, err = time.Parse(time.RFC3339Nano, t.UpdatedAt); err != nil {
		return empty, userapi.ErrInvalidResponse
	}
	item := WorkBatchItem{Action: q.Action, ID: t.ID, Key: t.Key, UpdatedAt: t.UpdatedAt, RequestKey: batchDigest("riido-item-v1", q.WorkspaceID, q.TeamID, q.Action, q.Key, t.ID), Status: "pending"}
	receipt, err := r.WorkReceipt(ctx, q.WorkspaceID, q.TeamID, item.RequestKey)
	if err != nil {
		return empty, err
	}
	if receipt.Found {
		if receipt.WorkID != item.ID {
			return empty, userapi.ErrConflict
		}
		item.Status = "already_saved"
		return item, nil
	}
	detail, err := r.WorkV2(ctx, t.Locator())
	if err != nil {
		return empty, err
	}
	if !sameBatchVersion(detail.UpdatedAt, item.UpdatedAt) {
		return empty, userapi.ErrConflict
	}
	detail.Work.CanEdit = detail.CanEdit
	previewBatchItem(&item, detail.Work)
	if item.Status == "blocked" {
		return item, userapi.ErrInvalidRequest
	}
	if !q.Deltas.Empty() {
		item.Effective, err = q.Deltas.apply(detail.Work, q.Changes, aliases)
		if err != nil {
			return empty, err
		}
	}
	return item, nil
}

// Details are rendered with milliseconds. Keep the original, full-precision
// reference timestamp in both the confirmation hash and the conditional write.
func sameBatchVersion(detail, reference string) bool {
	d, err := time.Parse(time.RFC3339Nano, detail)
	if err != nil {
		return false
	}
	r, err := time.Parse(time.RFC3339Nano, reference)
	return err == nil && (d.Equal(r) || d.Equal(r.Truncate(time.Millisecond)))
}

var ErrBatchIncomplete = errors.New("some work changes were not confirmed")

func (item WorkBatchItem) effectiveChange(change userauth.WorkChange) userauth.WorkChange {
	if item.Effective != nil {
		change.WorkFields = *item.Effective
	}
	return change
}

func (result *WorkBatchResult) apply(ctx context.Context, c *userauth.Client, g userauth.Credential, change userauth.WorkChange) error {
	var failed bool
	for i := range result.Items {
		item := &result.Items[i]
		if item.Status != "pending" {
			continue
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		change.ComponentID, change.ExpectedUpdatedAt, change.Key = item.ID, item.UpdatedAt, item.RequestKey
		write := item.effectiveChange(change)
		writeCtx, receipt := userauth.WithComponentReceipt(ctx, write.Action == "ARCHIVE" || write.Action == "RESTORE" || write.Action == "UPDATE" && (write.HasAssignments() || write.PriorityID != nil))
		saved, err := c.SubmitWorkChange(writeCtx, g, write)
		if err == nil && saved == item.ID {
			item.Status = "saved"
			if receipt != nil {
				fields := map[string]any{}
				receipt.AddTo(fields)
				item.addSavedFields(write, fields)
			}
			continue
		}
		if errors.Is(err, userauth.ErrReauthRequired) {
			item.Status, item.Code = "failed", "AUTH_REQUIRED"
			return err
		}
		failed = true
		var remote *userauth.Error
		if !errors.As(err, &remote) || remote.Code == "WORK_CHANGE_UNCONFIRMED" {
			item.Status, item.Code = "unconfirmed", "WORK_CHANGE_UNCONFIRMED"
			return ErrBatchIncomplete
		}
		item.Status, item.Code = "failed", remote.Code
	}
	if failed {
		return ErrBatchIncomplete
	}
	return nil
}

func previewBatchItem(item *WorkBatchItem, w userapi.Work) {
	if w.Status != nil {
		item.Before = w.Status.StatusType
	}
	if item.Before == "backlog" || item.Before == "intake" {
		item.Status, item.Code = "blocked", "NOT_ACTIVE_TASK"
		return
	}
	if w.CanEdit != nil && !*w.CanEdit {
		item.Status, item.Code = "blocked", "READ_ONLY"
		return
	}
	if w.IsArchived && item.Action != "RESTORE" && item.Action != "ARCHIVE" {
		item.Status, item.Code = "blocked", "ARCHIVED"
		return
	}
	switch item.Action {
	case "UPDATE":
		item.Before = ""
		return
	case "START":
		item.After = "inProgress"
	case "DONE":
		item.After = "completed"
	case "ARCHIVE", "RESTORE":
		item.Before = "active"
		if w.IsArchived {
			item.Before = "archived"
		}
		item.After = "archived"
		if item.Action == "RESTORE" {
			item.After = "active"
		}
	}
	if item.Before == item.After && (item.Action != "DONE" || w.IsDone) {
		item.Status = "unchanged"
	}
}

// This projection is available only when a new write returned its receipt.
// A previous-key lookup confirms the ID alone, never infer past values.
func (item *WorkBatchItem) addSavedFields(write userauth.WorkChange, fields map[string]any) {
	if write.HasAssignments() {
		item.Results, _ = fields["results"].([]map[string]any)
		if success, ok := fields["success"].(bool); ok {
			item.Success = &success
		} else {
			item.RelationDataWarning = "변경은 저장됐지만 참여자 또는 라벨의 ID별 결과를 확인할 수 없습니다."
		}
	}
	if write.PriorityID != nil {
		id, _ := fields["component_priority_id"].(string)
		if value, ok := fields["score"].(float64); ok && id != "" {
			item.Score, item.ComponentPriorityID = &value, id
		} else {
			item.ComponentDataWarning = "저장 시점의 점수 행과 점수를 확인할 수 없습니다."
		}
	}
	if write.Action == "ARCHIVE" || write.Action == "RESTORE" {
		kind, _ := fields["component_type"].(string)
		if value, ok := fields["archived"].(bool); ok && kind != "" {
			item.Archived, item.ComponentType = &value, kind
		} else {
			item.ComponentDataWarning = "저장 시점의 보관 여부를 확인할 수 없습니다."
		}
	}
}
