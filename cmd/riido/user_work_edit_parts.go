package main

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"time"

	"github.com/teamswyg/riido-daemon/internal/cliui"
	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

type workEditStep struct {
	Name    string              `json:"name"`
	Key     string              `json:"idempotencyKey"`
	Status  string              `json:"status"`
	Changes userauth.WorkFields `json:"changes"`
	Result  map[string]any      `json:"result,omitempty"`
}

// Each update still requires its own grant. Never send dates or planning
// fields under the title scope. A retry uses the same key for each step.
func splitWorkEdit(v userauth.WorkFields) []workEditStep {
	var steps []workEditStep
	add := func(name string, fields userauth.WorkFields) {
		steps = append(steps, workEditStep{Name: name, Changes: fields, Status: "not_attempted"})
	}
	if v.HasDates() {
		add("dates", userauth.WorkFields{StartDate: v.StartDate, EndDate: v.EndDate, ClearStartDate: v.ClearStartDate, ClearEndDate: v.ClearEndDate})
	}
	if v.HasPlanning() {
		add("planning", userauth.WorkFields{Estimate: v.Estimate, ClearEstimate: v.ClearEstimate, Urgent: v.Urgent, Importance: v.Importance})
	}
	if v.Title != nil || v.StatusID != nil || v.MetadataDescription != nil || v.ClearMetadataDescription || v.ComponentOrder != nil || v.BoardOrder != nil {
		add("title_status", userauth.WorkFields{Title: v.Title, StatusID: v.StatusID, MetadataDescription: v.MetadataDescription, ClearMetadataDescription: v.ClearMetadataDescription, CancellationReason: v.CancellationReason, ComponentOrder: v.ComponentOrder, BoardOrder: v.BoardOrder})
	}
	return steps
}

func (c contextIO) submitWorkEditParts(id string, a contextcli.Args, plan workChangePreview, key string, steps []workEditStep) error {
	for i := range steps {
		steps[i].Key = fmt.Sprintf("%x", sha256.Sum256([]byte("riido-edit-v1/"+key+"/"+steps[i].Name)))
	}
	dry := a.Bool("--dry-run")
	data := map[string]any{"dryRun": dry, "reference": plan.Reference, "steps": steps, "idempotencyKey": key, "atomic": false}
	printSteps := func(w io.Writer, _ any) {
		fmt.Fprintln(w, "권한별로 순서대로 변경합니다. 실패하면 앞서 저장한 변경은 유지됩니다.")
		for _, s := range steps {
			fmt.Fprintf(w, "%s  %s  %s\n", s.Name, s.Status, s.Key)
		}
	}
	if dry {
		return c.succeed(a.JSON, contextcli.NewEnvelope(id, data), printSteps)
	}
	session, err := c.openUserSession(a)
	if err != nil {
		return c.fail(a.JSON, id, userAuthErrorFor(a, err))
	}
	timeout := a.Timeout
	if !a.HasValue("--timeout") {
		timeout = 5 * time.Minute
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	target := plan.targetRequest
	for i := range steps {
		step := &steps[i]
		stepCtx, component := userauth.WithComponentReceipt(ctx, a.Value("--return-component-data") != "false")
		saved, e := session.ChangeWork(stepCtx, "UPDATE", plan.WorkspaceID, plan.TeamID, step.Key, target, plan.parentRequest, step.Changes)
		if e != nil {
			step.Status = "unconfirmed"
			if !a.JSON {
				printSteps(c.stdout, data)
				return c.finishWorkChange(id, a, workChangeUsage[plan.Action], plan.WorkspaceID, plan.TeamID, step.Key, "", e)
			}
			reason := contextcli.Fail(contextcli.CodeIncomplete, "변경 도중 중단됐습니다. 단계별 저장 결과를 확인하세요", workReceiptFollowUp(a, plan.WorkspaceID, plan.TeamID, step.Key))
			reason.NoRetry = true
			env := contextcli.FailureEnvelope(id, reason)
			env.Data = data
			if err := writeEnvelope(c.stdout, env); err != nil {
				return err
			}
			return reportedExit{code: reason.ExitCode()}
		}
		step.Status = "saved"
		if component != nil {
			step.Result = map[string]any{}
			component.AddTo(step.Result)
			attachSavedLink(a, step.Result)
		}
		data["workId"] = cliui.Safe(saved)
		target.Reference = saved
		target.WorkURL = nil
		target.LocatorVersion = 2
		target.WorkspaceID = plan.WorkspaceID
		target.TeamID = plan.TeamID
	}
	return c.succeed(a.JSON, contextcli.NewEnvelope(id, data), printSteps)
}
