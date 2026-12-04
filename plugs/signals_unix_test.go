//go:build unix

package plugs_test

import (
	"context"
	"syscall"
	"testing"
	"time"

	"github.com/hay-kot/appkit/plugs"
)

// SIGWINCH is ignored by default, so delivering it to the test process is
// harmless unless the manager subscribed to it.
func TestManager_WithNoSignalsIgnoresOSSignals(t *testing.T) {
	mgr := newTestManager(t, plugs.WithSignals())

	ran := make(chan struct{})
	mgr.AddFunc("p", func(ctx context.Context) error {
		close(ran)
		<-ctx.Done()
		return nil
	})

	errCh := make(chan error, 1)
	go func() { errCh <- mgr.Start(context.Background()) }()
	<-ran

	if err := syscall.Kill(syscall.Getpid(), syscall.SIGWINCH); err != nil {
		t.Fatalf("send SIGWINCH: %v", err)
	}

	select {
	case err := <-errCh:
		t.Fatalf("Start returned after SIGWINCH with signals disabled: %v", err)
	case <-time.After(100 * time.Millisecond):
	}

	mgr.Shutdown()
	if err := <-errCh; err != nil {
		t.Errorf("expected nil, got %v", err)
	}
}

func TestManager_ConfiguredSignalTriggersShutdown(t *testing.T) {
	mgr := newTestManager(t, plugs.WithSignals(syscall.SIGUSR1))

	ran := make(chan struct{})
	mgr.AddFunc("p", func(ctx context.Context) error {
		close(ran)
		<-ctx.Done()
		return nil
	})

	errCh := make(chan error, 1)
	go func() { errCh <- mgr.Start(context.Background()) }()
	<-ran

	if err := syscall.Kill(syscall.Getpid(), syscall.SIGUSR1); err != nil {
		t.Fatalf("send SIGUSR1: %v", err)
	}

	select {
	case err := <-errCh:
		if err != nil {
			t.Errorf("expected nil, got %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Start did not return after SIGUSR1")
	}
}
