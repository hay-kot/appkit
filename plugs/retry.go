package plugs

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// runWithRetry executes p.Start up to opts.maxAttempts total times and
// returns nil when an attempt succeeds.
//
// Once ctx is done, the manager is shutting down: an error that matches
// ctx.Err() is a clean exit, and any other error is returned without a retry.
// A shutdown that arrives during a backoff wait ends the retries with nil,
// because the plugin still had attempts left.
func runWithRetry(ctx context.Context, p Plugin, opts *managerOpts) error {
	runCount := max(1, opts.maxAttempts)

	for attempt := range runCount {
		err := safeStart(ctx, p)
		if err == nil {
			return nil
		}
		if ctxErr := ctx.Err(); ctxErr != nil {
			if errors.Is(err, ctxErr) {
				return nil
			}
			return pluginError(p, err)
		}
		if attempt == runCount-1 {
			return pluginError(p, err)
		}

		opts.log.Warn("plugs: plugin failed, retrying",
			"plugin", p.Name(),
			"attempt", attempt+1,
			"remaining", runCount-attempt-1,
			"err", err,
		)

		if !sleep(ctx, opts.backoff(attempt)) {
			return nil
		}
	}
	return nil
}

func pluginError(p Plugin, err error) error {
	var panicErr *PanicError
	if errors.As(err, &panicErr) {
		return err
	}
	return fmt.Errorf("plugin %q: %w", p.Name(), err)
}

// safeStart invokes p.Start with a recover so a panic becomes a PanicError.
func safeStart(ctx context.Context, p Plugin) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = &PanicError{Name: p.Name(), Value: r}
		}
	}()
	return p.Start(ctx)
}

// sleep waits for d or ctx cancellation. Returns false if ctx was cancelled.
func sleep(ctx context.Context, d time.Duration) bool {
	if d <= 0 {
		return ctx.Err() == nil
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-timer.C:
		return true
	case <-ctx.Done():
		return false
	}
}
