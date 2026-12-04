package plugs_test

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/hay-kot/appkit/plugs"
	"github.com/hay-kot/appkit/retry"
)

func Example() {
	mgr := plugs.New(plugs.WithSignals())

	started := make(chan struct{})
	mgr.AddFunc("worker", func(ctx context.Context) error {
		close(started)
		<-ctx.Done()
		fmt.Println("worker: stopping")
		return nil
	})
	mgr.AddFunc("stopper", func(context.Context) error {
		<-started
		mgr.Shutdown()
		return nil
	})

	err := mgr.Start(context.Background())
	fmt.Println("start returned:", err)
	// Output:
	// worker: stopping
	// start returned: <nil>
}

func ExampleManager_Start() {
	mgr := plugs.New(plugs.WithSignals())
	mgr.AddFunc("worker", func(ctx context.Context) error {
		<-ctx.Done()
		return nil
	})

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()

	// A parent context that ends is a clean shutdown.
	fmt.Println(mgr.Start(ctx))
	// Output: <nil>
}

func Example_httpServer() {
	// Run it against a real listener. It has no Output comment because it
	// opens a port.
	mgr := plugs.New()
	mgr.AddFunc("http", func(ctx context.Context) error {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			return err
		}
		srv := &http.Server{Handler: http.NewServeMux(), ReadHeaderTimeout: 5 * time.Second}

		go func() {
			<-ctx.Done()
			shutdownCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			_ = srv.Shutdown(shutdownCtx)
		}()

		// Serve returns http.ErrServerClosed after Shutdown. The manager
		// reports any error that is not ctx.Err(), so the plugin filters it.
		if err := srv.Serve(ln); !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	})

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	fmt.Println(mgr.Start(ctx))
}

func ExamplePlugin() {
	mgr := plugs.New(plugs.WithSignals())
	mgr.Add(&ticker{})
	mgr.Shutdown() // no-op: the run has not started

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	fmt.Println(mgr.Start(ctx))
	// Output: <nil>
}

// ticker is a Plugin with its own type. PluginFunc covers most plugins.
type ticker struct{}

func (*ticker) Name() string { return "ticker" }

func (*ticker) Start(ctx context.Context) error {
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return nil
	}
}

func ExamplePluginFunc() {
	p := plugs.PluginFunc("cache", func(context.Context) error { return nil })
	fmt.Println(p.Name(), p.Start(context.Background()))
	// Output: cache <nil>
}

func ExamplePluginErrors() {
	errDisk := errors.New("disk full")
	errNet := errors.New("network down")

	mgr := plugs.New(plugs.WithSignals())
	mgr.AddFunc("disk", func(context.Context) error { return errDisk })
	mgr.AddFunc("net", func(context.Context) error { return errNet })

	err := mgr.Start(context.Background())

	var pe *plugs.PluginErrors
	if errors.As(err, &pe) {
		fmt.Println("failures:", len(pe.Errors))
	}
	fmt.Println(errors.Is(err, errDisk), errors.Is(err, errNet))
	// Output:
	// failures: 2
	// true true
}

func ExamplePanicError() {
	mgr := plugs.New(plugs.WithSignals())
	mgr.AddFunc("risky", func(context.Context) error { panic("boom") })

	err := mgr.Start(context.Background())

	var pe *plugs.PanicError
	if errors.As(err, &pe) {
		fmt.Println(pe.Name, pe.Value)
	}
	// Output: risky boom
}

func ExampleWithMaxAttempts() {
	var runs atomic.Int32
	mgr := plugs.New(
		plugs.WithSignals(),
		plugs.WithMaxAttempts(3),
		plugs.WithBackoff(retry.Constant(0)),
	)
	mgr.AddFunc("flaky", func(context.Context) error {
		if runs.Add(1) < 3 {
			return errors.New("not ready")
		}
		return nil
	})

	fmt.Println(mgr.Start(context.Background()), "runs:", runs.Load())
	// Output: <nil> runs: 3
}

func ExampleWithBackoff() {
	// Package retry backoffs work here. Jitter adds randomness to the
	// default exponential backoff.
	mgr := plugs.New(
		plugs.WithMaxAttempts(5),
		plugs.WithBackoff(retry.Jitter(plugs.DefaultBackoff)),
	)
	fmt.Println(mgr != nil, plugs.DefaultBackoff(0), plugs.DefaultBackoff(1))
	// Output: true 100ms 200ms
}

func ExampleWithMaxAttempts_permanent() {
	var runs atomic.Int32
	errConfig := errors.New("bad config")

	mgr := plugs.New(
		plugs.WithSignals(),
		plugs.WithMaxAttempts(5),
		plugs.WithBackoff(retry.Constant(0)),
	)
	mgr.AddFunc("db", func(context.Context) error {
		runs.Add(1)
		return retry.Permanent(errConfig) // retrying cannot fix this
	})

	err := mgr.Start(context.Background())
	fmt.Println(errors.Is(err, errConfig), "runs:", runs.Load())
	// Output: true runs: 1
}

func ExampleWithTimeout() {
	release := make(chan struct{})
	exited := make(chan struct{})

	mgr := plugs.New(plugs.WithSignals(), plugs.WithTimeout(10*time.Millisecond))
	mgr.AddFunc("stuck", func(context.Context) error {
		<-release // ignores ctx
		close(exited)
		return nil
	})

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	err := mgr.Start(ctx)
	fmt.Println("timed out:", errors.Is(err, context.DeadlineExceeded))

	// The run stays active until the plugin exits.
	fmt.Println("restart:", mgr.Start(context.Background()))

	close(release)
	<-exited
	// Output:
	// timed out: true
	// restart: plugs: manager already started
}

func ExampleErrManagerAlreadyStarted() {
	mgr := plugs.New(plugs.WithSignals())
	mgr.AddFunc("main", func(ctx context.Context) error {
		err := mgr.Start(ctx) // second Start during a run
		fmt.Println(errors.Is(err, plugs.ErrManagerAlreadyStarted))
		return nil
	})

	fmt.Println(mgr.Start(context.Background()))
	// Output:
	// true
	// <nil>
}

func ExampleWithSignals() {
	// With no signals the manager ignores OS signals. It stops on ctx,
	// Shutdown or a plugin error.
	mgr := plugs.New(plugs.WithSignals())
	mgr.AddFunc("worker", func(ctx context.Context) error {
		<-ctx.Done()
		return nil
	})

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	fmt.Println(mgr.Start(ctx))

	// To handle signals, list them: plugs.WithSignals(os.Interrupt, syscall.SIGTERM).
	// Output: <nil>
}

type printLogger struct{}

func (printLogger) Debug(string, ...any) {}
func (printLogger) Info(msg string, _ ...any) {
	fmt.Println("info:", msg)
}
func (printLogger) Warn(string, ...any)  {}
func (printLogger) Error(string, ...any) {}

func ExampleWithLogger() {
	mgr := plugs.New(plugs.WithSignals(), plugs.WithLogger(printLogger{}))
	mgr.AddFunc("worker", func(ctx context.Context) error {
		<-ctx.Done()
		return nil
	})

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_ = mgr.Start(ctx)
	// Output: info: plugs: shutting down
}

func ExampleNop() {
	l := plugs.Nop()
	l.Info("discarded", "key", "value")
	fmt.Println("ok")
	// Output: ok
}
