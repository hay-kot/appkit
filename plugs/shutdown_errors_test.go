package plugs_test

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hay-kot/appkit/plugs"
)

func TestManager_ParentDeadlineErrorIsCleanShutdown(t *testing.T) {
	mgr := newTestManager(t)
	mgr.AddFunc("p", func(ctx context.Context) error {
		<-ctx.Done()
		return fmt.Errorf("serve: %w", ctx.Err())
	})

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()

	if err := mgr.Start(ctx); err != nil {
		t.Errorf("want nil for ctx.Err() under a parent deadline, got %v", err)
	}
}

func TestManager_ErrorAfterShutdownIsReportedForEveryMaxAttempts(t *testing.T) {
	for _, attempts := range []int{1, 3} {
		t.Run(fmt.Sprintf("attempts=%d", attempts), func(t *testing.T) {
			errClose := errors.New("close failed")
			mgr := newTestManager(t, plugs.WithMaxAttempts(attempts))

			var runs atomic.Int32
			mgr.AddFunc("p", func(ctx context.Context) error {
				runs.Add(1)
				<-ctx.Done()
				return errClose
			})
			go func() {
				time.Sleep(10 * time.Millisecond)
				mgr.Shutdown()
			}()

			err := mgr.Start(context.Background())
			if !errors.Is(err, errClose) {
				t.Errorf("want error after shutdown reported, got %v", err)
			}
			if got := runs.Load(); got != 1 {
				t.Errorf("error after shutdown must not retry: runs=%d", got)
			}
		})
	}
}

// A context.Canceled from the plugin's own work, while the manager ctx is
// still live, is a failure like any other error.
func TestManager_CanceledFromOtherContextIsReported(t *testing.T) {
	mgr := newTestManager(t)
	mgr.AddFunc("p", func(context.Context) error {
		inner, cancel := context.WithCancel(context.Background())
		cancel()
		return fmt.Errorf("dial: %w", inner.Err())
	})

	err := mgr.Start(context.Background())
	var pe *plugs.PluginErrors
	if !errors.As(err, &pe) || !errors.Is(err, context.Canceled) {
		t.Errorf("want *PluginErrors wrapping context.Canceled, got %v", err)
	}
}
