package retry_test

import (
	"math"
	"testing"
	"time"

	"github.com/hay-kot/appkit/retry"
)

func TestExponential_DoublesAndCaps(t *testing.T) {
	b := retry.Exponential(100*time.Millisecond, 5*time.Second)
	cases := map[int]time.Duration{
		-1:  0,
		0:   100 * time.Millisecond,
		1:   200 * time.Millisecond,
		5:   3200 * time.Millisecond,
		6:   5 * time.Second,
		100: 5 * time.Second,
	}
	for attempt, want := range cases {
		if got := b(attempt); got != want {
			t.Errorf("b(%d) = %v, want %v", attempt, got, want)
		}
	}
}

func TestExponential_NoCapDoesNotOverflow(t *testing.T) {
	b := retry.Exponential(time.Second, 0)
	if got := b(10); got != 1024*time.Second {
		t.Errorf("b(10) = %v", got)
	}
	if got := b(200); got != time.Duration(math.MaxInt64) {
		t.Errorf("b(200) = %v, want max duration", got)
	}
}

func TestExponential_NonPositiveBaseIsZero(t *testing.T) {
	if got := retry.Exponential(0, time.Second)(3); got != 0 {
		t.Errorf("got %v, want 0", got)
	}
}

func TestConstant(t *testing.T) {
	b := retry.Constant(time.Second)
	for _, n := range []int{0, 1, 50} {
		if got := b(n); got != time.Second {
			t.Errorf("b(%d) = %v", n, got)
		}
	}
}

func TestJitter_StaysInUpperHalf(t *testing.T) {
	b := retry.Jitter(retry.Constant(time.Second))
	for range 1000 {
		got := b(0)
		if got < 500*time.Millisecond || got > time.Second {
			t.Fatalf("jittered wait %v outside [500ms, 1s]", got)
		}
	}
	if got := retry.Jitter(retry.Constant(0))(0); got != 0 {
		t.Errorf("Jitter of 0 = %v", got)
	}
}
