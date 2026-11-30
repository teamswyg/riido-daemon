package saasplane

import (
	"path/filepath"
	"strings"
	"testing"

	assignmentcontract "github.com/teamswyg/riido-contracts/assignment"
)

func TestTaskRequestPreservesPrivateWorktreeAndReferenceContext(t *testing.T) {
	reference := filepath.Join(t.TempDir(), "reference notes")
	prompt := "Review the selected branch.\n\nReference folders:\n- " + reference
	assignment := assignmentcontract.Assignment{
		ID:              "assignment-fixture",
		RuntimeProvider: "codex",
		Prompt:          prompt,
		Worktree: &assignmentcontract.AssignmentWorktree{
			RepositoryFullName: "fixture/private-repo",
			RepositoryURL:      "https://github.com/fixture/private-repo",
			BranchName:         "review-topic",
			Source:             "connected_pull_request",
			IsPrivate:          true,
		},
	}
	req := taskRequestFromAssignment(assignment)
	if req.Worktree == nil || req.Worktree == assignment.Worktree || *req.Worktree != *assignment.Worktree {
		t.Fatal("assignment conversion lost or aliased the private checkout snapshot")
	}
	if req.ProviderNeutralPrompt != prompt || !strings.Contains(req.Prompt, reference) {
		t.Fatal("assignment conversion dropped reference-folder prompt context")
	}
	req.Worktree.BranchName = "another-topic"
	if assignment.Worktree.BranchName != "review-topic" {
		t.Fatal("execution modified the assignment checkout snapshot")
	}
}
