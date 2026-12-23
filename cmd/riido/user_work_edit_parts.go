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

// Only repeated member or label deltas use the legacy per-step retry keys.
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
			if component != nil {
				collectWorkRelationResults(data, steps)
			}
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
	if a.Value("--return-component-data") != "false" {
		collectWorkRelationResults(data, steps)
	}
	return c.succeed(a.JSON, contextcli.NewEnvelope(id, data), printSteps)
}

// Keep retry order and per-step states. Only a confirmed receipt can identify a
// resolved member or label, since the CLI also accepts names as selectors.
func collectWorkRelationResults(out map[string]any, steps []workEditStep) {
	var rows []map[string]any
	success := true
	incomplete := false
	for _, step := range steps {
		if step.Status != "saved" {
			success = false
			continue
		}
		items, ok := step.Result["results"].([]map[string]any)
		if !ok || len(items) == 0 {
			incomplete = true
			continue
		}
		rows = append(rows, items...)
		for _, name := range []string{"component_id", "workspace_id", "team_id"} {
			out[name] = step.Result[name]
		}
		success = success && step.Result["success"] == true
	}
	if len(rows) > 0 {
		out["results"] = rows
	}
	if incomplete {
		out["relationDataWarning"] = "일부 단계에서 참여자 또는 라벨의 저장 결과를 확인할 수 없습니다."
	}
	if !success || (!incomplete && len(rows) > 0) {
		out["success"] = success
	}
}
