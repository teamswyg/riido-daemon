package userauth

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Replay a fixed read at most once. Respect explicit server advice. Do not hold a
// protected session lock indefinitely or retry earlier than the server allows.
func waitForReadRetry(ctx context.Context, res *http.Response) (bool, error) {
	gateway := res.StatusCode == http.StatusBadGateway || res.StatusCode == http.StatusServiceUnavailable || res.StatusCode == http.StatusGatewayTimeout
	if !gateway && res.StatusCode != http.StatusTooManyRequests {
		return false, nil
	}
	header := res.Header.Get("Retry-After")
	wait, ok := readRetryDelay(header, time.Now())
	if gateway && header == "" {
		wait, ok = 350*time.Millisecond, true
	}
	if !ok || wait > 5*time.Second {
		return false, nil
	}
	if until, ok := ctx.Deadline(); ok && time.Until(until) <= wait {
		return false, nil
	}
	_ = res.Body.Close()
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false, ctx.Err()
	case <-timer.C:
		return true, ctx.Err()
	}
}

func readRetryDelay(header string, now time.Time) (time.Duration, bool) {
	value := strings.TrimSpace(header)
	if seconds, err := strconv.ParseUint(value, 10, 32); err == nil {
		return time.Duration(seconds) * time.Second, true
	}
	date, err := http.ParseTime(value)
	if err != nil {
		return 0, false
	}
	return max(0, date.Sub(now)), true
}
