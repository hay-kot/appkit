package retry_test

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/hay-kot/appkit/retry"
)

func ExampleDo() {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	calls := 0
	connect := func(ctx context.Context) error {
		calls++
		if calls < 3 {
			return errors.New("connection refused")
		}
		return nil
	}

	err := retry.Do(ctx, connect,
		retry.WithAttempts(5),
		retry.WithBackoff(retry.Jitter(retry.Exponential(time.Millisecond, 10*time.Millisecond))),
		retry.WithOnRetry(func(attempt int, err error, wait time.Duration) {
			fmt.Printf("attempt %d failed: %v\n", attempt, err)
		}),
	)
	fmt.Println("err:", err)
	// Output:
	// attempt 1 failed: connection refused
	// attempt 2 failed: connection refused
	// err: <nil>
}

func ExamplePermanent() {
	errBadConfig := errors.New("bad config")
	calls := 0
	err := retry.Do(context.Background(), func(context.Context) error {
		calls++
		return retry.Permanent(errBadConfig)
	})
	fmt.Println(calls, errors.Is(err, errBadConfig))
	// Output: 1 true
}

func ExampleWithAttempts() {
	calls := 0
	err := retry.Do(context.Background(), func(context.Context) error {
		calls++
		return errors.New("still down")
	}, retry.WithAttempts(4), retry.WithBackoff(retry.Constant(0)))
	fmt.Println(calls, err)
	// Output: 4 still down
}

func ExampleExponential() {
	b := retry.Exponential(100*time.Millisecond, time.Second)
	for attempt := range 6 {
		fmt.Println(attempt, b(attempt))
	}
	// Output:
	// 0 100ms
	// 1 200ms
	// 2 400ms
	// 3 800ms
	// 4 1s
	// 5 1s
}

func ExampleConstant() {
	b := retry.Constant(250 * time.Millisecond)
	fmt.Println(b(0), b(7))
	// Output: 250ms 250ms
}

func ExampleJitter() {
	b := retry.Jitter(retry.Constant(time.Second))
	wait := b(0)
	fmt.Println(wait >= 500*time.Millisecond && wait <= time.Second)
	// Output: true
}

func ExampleWithOnRetry() {
	err := retry.Do(context.Background(), func(context.Context) error {
		return errors.New("busy")
	},
		retry.WithAttempts(3),
		retry.WithBackoff(retry.Constant(time.Millisecond)),
		retry.WithOnRetry(func(attempt int, err error, wait time.Duration) {
			fmt.Printf("attempt %d: %v, waiting %v\n", attempt, err, wait)
		}),
	)
	fmt.Println("err:", err)
	// Output:
	// attempt 1: busy, waiting 1ms
	// attempt 2: busy, waiting 1ms
	// err: busy
}

func Example_cancel() {
	ctx, cancel := context.WithCancel(context.Background())
	errDown := errors.New("down")

	err := retry.Do(ctx, func(context.Context) error {
		cancel() // cancelled while fn runs: Do returns fn's error without a retry
		return errDown
	}, retry.WithAttempts(5))
	fmt.Println(errors.Is(err, errDown), errors.Is(err, context.Canceled))

	// Cancelled during the wait: the error wraps both.
	ctx, cancel = context.WithTimeout(context.Background(), 5*time.Millisecond)
	defer cancel()
	err = retry.Do(ctx, func(context.Context) error { return errDown },
		retry.WithBackoff(retry.Constant(time.Hour)))
	fmt.Println(errors.Is(err, context.DeadlineExceeded), errors.Is(err, errDown))
	// Output:
	// true false
	// true true
}
