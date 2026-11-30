package supervisor

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	assignmentcontract "github.com/teamswyg/riido-contracts/assignment"
	"github.com/teamswyg/riido-daemon/internal/agentbridge"
	"github.com/teamswyg/riido-daemon/internal/agentbridge/bridge"
	"github.com/teamswyg/riido-daemon/internal/agentbridge/controlplane"
	"github.com/teamswyg/riido-daemon/internal/agentbridge/runtimeactor"
	"github.com/teamswyg/riido-daemon/internal/process"
	"github.com/teamswyg/riido-daemon/internal/provider/codex"
	"github.com/teamswyg/riido-daemon/internal/workdir"
)

func TestSupervisorStartsInIsolatedWorkspaceAfterPrivateCheckoutFailure(t *testing.T) {
	original := runAssignmentGitClone
	runAssignmentGitClone = func(_ context.Context, _ string, args []string) error {
		if err := os.WriteFile(filepath.Join(args[len(args)-1], "partial"), []byte("partial source"), 0o600); err != nil {
			return err
		}
		return classifyAssignmentGitCloneFailure([]byte("fatal: Authentication failed for https://fixture-secret@github.com"))
	}
	t.Cleanup(func() { runAssignmentGitClone = original })
	source := controlplane.NewMemorySource()
	source.Enqueue(privateWorktreeRequest())
	reporter := newReporterProbe()
	fake := process.NewFake()
	running := process.NewFakeRunning()
	fake.NextRunning = running
	rt := startNamedRuntime(t, fake, "rt-codex", "codex")

	startRoutingSupervisor(t, Config{
		DaemonID: "daemon-1",
		Runtime:  rt,
		Source:   source,
		Reporter: reporter,
		Workdir:  workdir.NewFSAdapter(t.TempDir()),
	})
	expectStartedTask(t, reporter, "asn-private")
	expectProcessStarted(t, running, "checkout failure prevented provider startup")
	completeFakeProcess(running)
	res := expectTaskResult(t, reporter, "isolated run did not finish")
	if res.Status != agentbridge.ResultCompleted || res.ExecutionContext == nil || res.ExecutionContext.WorkspaceKind != "isolated" {
		t.Fatalf("isolated result = %+v", res)
	}
	if _, err := os.Stat(filepath.Join(res.Workdir, "partial")); !os.IsNotExist(err) {
		t.Fatalf("partial checkout visible: %v", err)
	}
}

func TestSupervisorStartsPrivateAssignmentAfterGitClone(t *testing.T) {
	clones := captureRunAssignmentGitClone(t)
	source := controlplane.NewMemorySource()
	source.Enqueue(privateWorktreeRequest())
	reporter := newReporterProbe()
	fake := process.NewFake()
	running := process.NewFakeRunning()
	fake.NextRunning = running
	rt := startNamedRuntime(t, fake, "rt-codex", "codex")
	startRoutingSupervisor(t, Config{
		DaemonID: "daemon-1", Runtime: rt, Source: source, Reporter: reporter,
		Workdir: workdir.NewFSAdapter(t.TempDir()),
	})
	expectStartedTask(t, reporter, "asn-private")
	completeFakeProcess(running)
	res := expectTaskResult(t, reporter, "private task did not finish")
	if res.Status != agentbridge.ResultCompleted || len(*clones) == 0 {
		t.Fatalf("private task result = %+v, clone arguments = %v", res, *clones)
	}
}

func TestSupervisorStartsCodexAfterAuthenticatedPrivateBranchCheckout(t *testing.T) {
	fixture := newPrivateGitFixture(t)
	git, root := fixture.git, fixture.root
	seed := filepath.Join(root, "seed")
	privateFixtureGit(t, git, "-C", seed, "checkout", "-b", "review-topic")
	if err := os.WriteFile(filepath.Join(seed, "README.md"), []byte("selected branch fixture\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	privateFixtureGit(t, git, "-C", seed, "add", "README.md")
	privateFixtureGit(t, git, "-C", seed, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "-c", "commit.gpgsign=false", "commit", "-m", "selected branch")
	privateFixtureGit(t, git, "-C", seed, "push", filepath.Join(root, "fixture.git"), "review-topic")
	wantHead := privateFixtureGit(t, git, "-C", seed, "rev-parse", "HEAD")
	privateFixtureGit(t, git, "config", "--file", fixture.config, "credential.helper", `!f() { printf 'username=fixture\npassword=fixture-password\n'; }; f`)
	reference := filepath.Join(root, "reference notes")
	if err := os.Mkdir(reference, 0o700); err != nil {
		t.Fatal(err)
	}
	referenceFile := filepath.Join(reference, "README.md")
	if err := os.WriteFile(referenceFile, []byte("reference fixture\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// The control plane appends reference-folder context to the assignment prompt.
	prompt := "Review the selected branch.\n\nReference folders:\n- " + reference
	req := privateWorktreeRequest()
	req.Prompt, req.ProviderNeutralPrompt = prompt, prompt
	req.Worktree.RepositoryFullName = "fixture/private-repo"
	req.Worktree.RepositoryURL = "https://github.com/fixture/private-repo"
	req.Worktree.BranchName = "review-topic"
	source := controlplane.NewMemorySource()
	source.Enqueue(req)
	reporter := newReporterProbe()
	reporter.events = make(chan agentbridge.Event, 64)
	running := process.NewFakeRunning()
	adapter := &privateCheckoutCodexAdapter{stubAdapter: stubAdapter{name: "codex"}, requests: make(chan agentbridge.StartRequest, 1)}
	rt, err := runtimeactor.New(runtimeactor.Config{
		RuntimeID: "rt-codex", Adapters: []agentbridge.Adapter{adapter},
		Process: &process.Fake{NextRunning: running}, MaxConcurrent: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := rt.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = rt.Stop(ctx)
	})
	workspaceRoot := t.TempDir()
	startRoutingSupervisor(t, Config{
		DaemonID: "daemon-1", Runtime: rt, Source: source, Reporter: reporter,
		Workdir: workdir.NewFSAdapter(workspaceRoot),
	})
	expectStartedTask(t, reporter, req.ID)
	var cmd process.Command
	select {
	case cmd = <-running.StartedRecv():
	case <-time.After(15 * time.Second):
		t.Fatal("authenticated checkout did not start Codex")
	}
	start := <-adapter.requests
	rel, err := filepath.Rel(workspaceRoot, cmd.Dir)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		t.Fatalf("Codex did not start inside its assigned workspace: %q (%v)", cmd.Dir, err)
	}
	wantPrompt := prompt + "\n\nThe following configuration applies to this run. Repository instructions still apply.\n\n# Runtime configuration\n\n## Workflow\n\nworkflow: default\n"
	if cmd.Executable != "codex" || start.Cwd != cmd.Dir || start.Prompt != wantPrompt || fixture.authenticated.Load() == 0 {
		t.Fatal("Codex startup lost the checkout, authentication, or reference-folder prompt context")
	}
	content, err := os.ReadFile(filepath.Join(cmd.Dir, "README.md"))
	if err != nil || string(content) != "selected branch fixture\n" {
		t.Fatalf("selected branch was not materialized before Codex startup: %q (%v)", content, err)
	}
	if privateFixtureGit(t, git, "-C", cmd.Dir, "rev-parse", "HEAD") != wantHead || strings.TrimSpace(privateFixtureGit(t, git, "-C", cmd.Dir, "branch", "--show-current")) != "review-topic" {
		t.Fatal("Codex started on a different branch or commit")
	}
	completeFakeProcess(running)
	res := expectTaskResult(t, reporter, "authenticated private task did not finish")
	if res.Status != agentbridge.ResultCompleted || res.Workdir != cmd.Dir || res.ExecutionContext == nil || res.ExecutionContext.WorkspaceKind != "assignment_worktree" {
		t.Fatalf("authenticated private task result = %+v", res)
	}
	content, err = os.ReadFile(referenceFile)
	if err != nil || string(content) != "reference fixture\n" {
		t.Fatal("reference folder was modified by workspace preparation")
	}
}

// Use the real Codex command builder with simulated provider output.
type privateCheckoutCodexAdapter struct {
	stubAdapter
	requests chan agentbridge.StartRequest
}

func (a *privateCheckoutCodexAdapter) BuildStart(req agentbridge.StartRequest) (agentbridge.StartCommand, error) {
	a.requests <- req
	return codex.BuildStart(req, codex.StartOptions{})
}

func privateWorktreeRequest() bridge.TaskRequest {
	return bridge.TaskRequest{
		ID:                       "asn-private",
		Provider:                 "codex",
		Prompt:                   "fix private repo",
		AllowExperimentalRuntime: true,
		Worktree: &assignmentcontract.AssignmentWorktree{
			RepositoryFullName: "fixture/private-repo",
			RepositoryURL:      "https://github.com/fixture/private-repo",
			BranchName:         "main",
			IsPrivate:          true,
		},
		Metadata: map[string]string{
			MetadataWorkspaceID:         "ws-1",
			MetadataRunID:               "asn-private",
			controlplane.MetadataTaskID: "task-private",
		},
	}
}
