package plugs_test

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hay-kot/appkit/plugs"
	"github.com/hay-kot/appkit/retry"
)

func TestManager_PermanentErrorStopsRetries(t *testing.T) {
	errBad := errors.New("bad config")
	mgr := newTestManager(t, plugs.WithMaxAttempts(5), plugs.WithBackoff(retry.Constant(0)))

	var runs atomic.Int32
	mgr.AddFunc("p", func(context.Context) error {
		runs.Add(1)
		return retry.Permanent(errBad)
	})

	err := mgr.Start(context.Background())
	if !errors.Is(err, errBad) {
		t.Errorf("want errBad, got %v", err)
	}
	if got := runs.Load(); got != 1 {
		t.Errorf("runs = %d, want 1", got)
	}
}

func TestBackoffFunc_AcceptsRetryBackoffs(t *testing.T) {
	b := retry.Jitter(plugs.DefaultBackoff)
	if d := b(0); d < 50*time.Millisecond || d > 100*time.Millisecond {
		t.Errorf("b(0) = %v, want within [50ms, 100ms]", d)
	}
}
