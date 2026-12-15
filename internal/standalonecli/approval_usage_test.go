package standalonecli

import (
	"context"
	"errors"
	"testing"

	"github.com/teamswyg/riido-daemon/internal/userapi"
)

func TestUsageSeparatesDecisionFromBrowserAuthorization(t *testing.T) {
	var usage ApprovalUsage
	var launchErr error
	waits, launches := 0, 0
	s := &Service{
		origin: "https://monolith.api.riido.io", approvalUsage: &usage,
		openBrowser:    func(context.Context, string) error { launches++; return launchErr },
		onApprovalWait: func() { waits++ },
	}
	ctx := t.Context()
	if _, opened, err := s.OpenDeletionConfirmation(ctx, "ws", "id", "v", false); err != nil || opened || launches != 0 {
		t.Fatal("non-interactive deletion opened a browser")
	}
	for range 2 {
		if err := s.openApproval(ctx, "https://example.test"); err != nil {
			t.Fatal(err)
		}
	}
	if _, opened, err := s.OpenAttachmentDeletion(ctx, userapi.AttachmentPreview{}, true); err != nil || !opened {
		t.Fatal(err)
	}
	if _, opened, err := s.OpenDeletionConfirmation(ctx, "ws", "id", "v", true); err != nil || !opened {
		t.Fatal(err)
	}
	launchErr = ErrBrowserUnavailable
	if err := s.openApproval(ctx, "https://example.test"); !errors.Is(err, launchErr) {
		t.Fatal(err)
	}
	if _, _, err := s.OpenDeletionConfirmation(ctx, "ws", "id", "v", true); !errors.Is(err, launchErr) {
		t.Fatal(err)
	}
	if waits != 2 || launches != 6 || usage.Browser.Load() != 2 || usage.Decision.Load() != 2 || usage.Desktop.Load() != 0 {
		t.Fatalf("waits=%d launches=%d browser=%d decision=%d desktop=%d", waits, launches, usage.Browser.Load(), usage.Decision.Load(), usage.Desktop.Load())
	}
}
