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

func TestManager_NonPositiveTimeoutWaitsWithoutLimit(t *testing.T) {
	for _, d := range []time.Duration{0, -time.Second} {
		t.Run(fmt.Sprint(d), func(t *testing.T) {
			mgr := newTestManager(t, plugs.WithTimeout(d))
			mgr.AddFunc("slow-stop", func(ctx context.Context) error {
				<-ctx.Done()
				time.Sleep(30 * time.Millisecond)
				return nil
			})
			go func() {
				time.Sleep(10 * time.Millisecond)
				mgr.Shutdown()
			}()

			if err := mgr.Start(context.Background()); err != nil {
				t.Errorf("want nil with timeout %v, got %v", d, err)
			}
		})
	}
}

func TestManager_NoRestartUntilTimedOutPluginsExit(t *testing.T) {
	mgr := newTestManager(t, plugs.WithTimeout(10*time.Millisecond))

	release := make(chan struct{})
	var running atomic.Int32
	mgr.AddFunc("stuck", func(ctx context.Context) error {
		if n := running.Add(1); n > 1 {
			t.Errorf("plugin running %d times at once", n)
		}
		defer running.Add(-1)
		<-ctx.Done()
		<-release
		return nil
	})

	go func() {
		time.Sleep(10 * time.Millisecond)
		mgr.Shutdown()
	}()
	if err := mgr.Start(context.Background()); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("want timeout from first run, got %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := mgr.Start(ctx); !errors.Is(err, plugs.ErrManagerAlreadyStarted) {
		t.Fatalf("want ErrManagerAlreadyStarted while old plugins run, got %v", err)
	}

	close(release)
	waitFor(t, time.Second, func() bool {
		return !errors.Is(mgr.Start(ctx), plugs.ErrManagerAlreadyStarted)
	}, "Start accepted after old plugins exit")
}
