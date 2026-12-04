package plugs

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/hay-kot/appkit/retry"
)

// runWithRetry executes p.Start up to opts.maxAttempts total times and
// returns nil when an attempt succeeds.
//
// Once ctx is done, the manager is shutting down: an error that matches
// ctx.Err() is a clean exit, and any other error is returned without a retry.
// A shutdown that arrives during a backoff wait ends the retries with nil,
// because the plugin still had attempts left: retry.Do then returns an error
// that wraps ctx.Err().
func runWithRetry(ctx context.Context, p Plugin, opts *managerOpts) error {
	runCount := max(1, opts.maxAttempts)

	err := retry.Do(ctx,
		func(ctx context.Context) error { return safeStart(ctx, p) },
		retry.WithAttempts(runCount),
		retry.WithBackoff(opts.backoff),
		retry.WithOnRetry(func(attempt int, err error, _ time.Duration) {
			opts.log.Warn("plugs: plugin failed, retrying",
				"plugin", p.Name(),
				"attempt", attempt,
				"remaining", runCount-attempt,
				"err", err,
			)
		}),
	)
	if err == nil {
		return nil
	}
	if ctxErr := ctx.Err(); ctxErr != nil && errors.Is(err, ctxErr) {
		return nil
	}
	return pluginError(p, err)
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
