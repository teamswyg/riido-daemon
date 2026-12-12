package standalonecli

import (
	"context"
	"errors"
	"testing"
)

func TestApprovalNoticeOnlyAfterSuccessfulLaunch(t *testing.T) {
	failure := errors.New("browser failed")
	var launches, waits int
	service := &Service{
		openBrowser: func(context.Context, string) error {
			launches++
			if launches == 1 {
				return failure
			}
			return nil
		},
		onApprovalWait: func() { waits++ },
	}
	if err := service.openApproval(t.Context(), "https://example.test"); !errors.Is(err, failure) || waits != 0 {
		t.Fatalf("failed launch: err=%v waits=%d", err, waits)
	}
	if err := service.openApproval(t.Context(), "https://example.test"); err != nil || launches != 2 || waits != 1 {
		t.Fatalf("successful launch: err=%v launches=%d waits=%d", err, launches, waits)
	}
}
