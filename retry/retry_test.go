package retry_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/hay-kot/appkit/retry"
)

var errFail = errors.New("fail")

func noWait() retry.Option { return retry.WithBackoff(retry.Constant(0)) }

func failTimes(n int, calls *int) func(context.Context) error {
	return func(context.Context) error {
		*calls++
		if *calls <= n {
			return errFail
		}
		return nil
	}
}

func TestDo_SucceedsAfterFailures(t *testing.T) {
	var calls int
	err := retry.Do(context.Background(), failTimes(2, &calls), retry.WithAttempts(3), noWait())
	if err != nil || calls != 3 {
		t.Errorf("err=%v calls=%d, want nil and 3", err, calls)
	}
}

func TestDo_ReturnsLastErrorWhenAttemptsRunOut(t *testing.T) {
	var calls int
	err := retry.Do(context.Background(), failTimes(10, &calls), retry.WithAttempts(4), noWait())
	if err != errFail || calls != 4 { //nolint:errorlint // must be returned unwrapped
		t.Errorf("err=%v calls=%d, want errFail and 4", err, calls)
	}
}

func TestDo_DefaultsToThreeAttempts(t *testing.T) {
	var calls int
	_ = retry.Do(context.Background(), failTimes(10, &calls), noWait())
	if calls != 3 {
		t.Errorf("calls=%d, want 3", calls)
	}
}

func TestDo_NonPositiveAttemptsRetryUntilSuccess(t *testing.T) {
	for _, n := range []int{0, -1} {
		var calls int
		err := retry.Do(context.Background(), failTimes(20, &calls), retry.WithAttempts(n), noWait())
		if err != nil || calls != 21 {
			t.Errorf("WithAttempts(%d): err=%v calls=%d, want nil and 21", n, err, calls)
		}
	}
}

func TestDo_PermanentStopsAndKeepsCallerWrapping(t *testing.T) {
	var calls int
	err := retry.Do(context.Background(), func(context.Context) error {
		calls++
		return fmt.Errorf("load: %w", retry.Permanent(errFail))
	}, retry.WithAttempts(5), noWait())

	if calls != 1 {
		t.Errorf("calls=%d, want 1", calls)
	}
	if !errors.Is(err, errFail) || err.Error() != "load: fail" {
		t.Errorf("err=%q, want \"load: fail\" wrapping errFail", err)
	}
}

func TestPermanent_NilIsNil(t *testing.T) {
	if err := retry.Permanent(nil); err != nil {
		t.Errorf("Permanent(nil) = %v", err)
	}
}

func TestDo_CancelDuringBackoffReturnsCtxAndLastError(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	var calls int
	start := time.Now()
	err := retry.Do(ctx, func(context.Context) error {
		calls++
		time.AfterFunc(10*time.Millisecond, cancel)
		return errFail
	}, retry.WithAttempts(5), retry.WithBackoff(retry.Constant(time.Hour)))

	if time.Since(start) > time.Second {
		t.Fatal("Do did not return promptly after cancel")
	}
	if calls != 1 {
		t.Errorf("calls=%d, want 1", calls)
	}
	if !errors.Is(err, context.Canceled) || !errors.Is(err, errFail) {
		t.Errorf("err=%v, want both context.Canceled and errFail", err)
	}
}

func TestDo_ErrorAfterCtxDoneIsReturnedWithoutRetry(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	var calls int
	err := retry.Do(ctx, func(context.Context) error {
		calls++
		cancel()
		return errFail
	}, retry.WithAttempts(5), noWait())

	if calls != 1 || err != errFail { //nolint:errorlint // must be returned unwrapped
		t.Errorf("err=%v calls=%d, want errFail and 1", err, calls)
	}
}

func TestDo_OnRetryAndBackoffSeeAttemptNumbers(t *testing.T) {
	var backoffArgs, hookAttempts []int
	var hookWaits []time.Duration
	var calls int
	_ = retry.Do(context.Background(), failTimes(10, &calls),
		retry.WithAttempts(3),
		retry.WithBackoff(func(n int) time.Duration {
			backoffArgs = append(backoffArgs, n)
			return time.Duration(n) * time.Microsecond
		}),
		retry.WithOnRetry(func(attempt int, err error, wait time.Duration) {
			if err != errFail { //nolint:errorlint // exact error passed through
				t.Errorf("OnRetry err = %v", err)
			}
			hookAttempts = append(hookAttempts, attempt)
			hookWaits = append(hookWaits, wait)
		}),
	)

	if fmt.Sprint(backoffArgs) != "[0 1]" {
		t.Errorf("backoff args = %v, want [0 1]", backoffArgs)
	}
	if fmt.Sprint(hookAttempts) != "[1 2]" {
		t.Errorf("OnRetry attempts = %v, want [1 2]", hookAttempts)
	}
	if fmt.Sprint(hookWaits) != "[0s 1µs]" {
		t.Errorf("OnRetry waits = %v, want [0s 1µs]", hookWaits)
	}
}

func TestDo_PassesCtxToFn(t *testing.T) {
	type key struct{}
	ctx := context.WithValue(context.Background(), key{}, "v")
	_ = retry.Do(ctx, func(got context.Context) error {
		if got.Value(key{}) != "v" {
			t.Error("fn did not receive Do's ctx")
		}
		return nil
	})
}
