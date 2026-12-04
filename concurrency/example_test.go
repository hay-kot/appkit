package concurrency_test

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync/atomic"

	"github.com/hay-kot/appkit/concurrency"
)

func ExampleForEach() {
	var sum atomic.Int64
	err := concurrency.ForEach(context.Background(), 10, 3, func(_ context.Context, i int) error {
		sum.Add(int64(i))
		return nil
	})
	fmt.Println(sum.Load(), err)
	// Output: 45 <nil>
}

func ExampleForEach_firstError() {
	errBad := errors.New("bad job")
	err := concurrency.ForEach(context.Background(), 5, 1, func(_ context.Context, i int) error {
		if i == 2 {
			return errBad
		}
		return nil
	})
	fmt.Println(err)
	// Output: bad job
}

func ExampleForEachMergeResults() {
	words := []string{"a b", "c", "d e f"}
	out, err := concurrency.ForEachMergeResults(context.Background(), words, 2,
		func(_ context.Context, s string) ([]string, error) {
			var parts []string
			for _, r := range s {
				if r != ' ' {
					parts = append(parts, string(r))
				}
			}
			return parts, nil
		})
	sort.Strings(out) // order follows job completion, so sort for a stable result
	fmt.Println(out, err)
	// Output: [a b c d e f] <nil>
}

func ExampleNewPool() {
	pool := concurrency.NewPool(2, 10)

	var done atomic.Int64
	for range 5 {
		if err := pool.Submit(context.Background(), func(context.Context) { done.Add(1) }); err != nil {
			fmt.Println(err)
		}
	}
	pool.Close() // runs queued jobs, then returns

	fmt.Println(done.Load())
	fmt.Println(errors.Is(pool.Submit(context.Background(), func(context.Context) {}), concurrency.ErrPoolClosed))
	fmt.Println(pool.TrySubmit(func(context.Context) {}))
	// Output:
	// 5
	// true
	// false
}

func ExampleWithPanicHandler() {
	var recovered atomic.Value
	pool := concurrency.NewPool(1, 1, concurrency.WithPanicHandler(func(r any) {
		recovered.Store(r)
	}))
	_ = pool.Submit(context.Background(), func(context.Context) { panic("boom") })
	pool.Close()

	fmt.Println(recovered.Load())
	// Output: boom
}
