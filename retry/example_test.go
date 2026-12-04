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
