package plugs

import (
	"os"
	"syscall"
	"time"

	"github.com/hay-kot/appkit/retry"
)

// BackoffFunc returns the wait duration before retry attempt n (0-indexed for
// the first delay, i.e. after the first failure). Return 0 or negative for no
// delay. It is the same type as [retry.Backoff], so the backoffs from package
// retry work here too.
type BackoffFunc = retry.Backoff

var defaultBackoff = retry.Exponential(100*time.Millisecond, 5*time.Second)

// DefaultBackoff is exponential: 100ms, 200ms, 400ms, ... capped at 5s. It is
// deterministic; callers who want jitter should pass their own [BackoffFunc],
// for example retry.Jitter(plugs.DefaultBackoff).
func DefaultBackoff(attempt int) time.Duration { return defaultBackoff(attempt) }

type managerOpts struct {
	signals     []os.Signal
	timeout     time.Duration
	log         Logger
	maxAttempts int
	backoff     BackoffFunc
}

// Option configures a [Manager].
type Option func(*managerOpts)

func defaultOpts() *managerOpts {
	return &managerOpts{
		signals:     []os.Signal{os.Interrupt, syscall.SIGTERM},
		timeout:     5 * time.Second,
		log:         Nop(),
		maxAttempts: 1,
		backoff:     DefaultBackoff,
	}
}

// WithSignals sets the OS signals that trigger manager shutdown. Defaults to
// SIGINT and SIGTERM. Pass no signals to disable signal handling.
func WithSignals(sigs ...os.Signal) Option {
	return func(o *managerOpts) { o.signals = sigs }
}

// WithTimeout sets how long [Manager.Start] waits for plugins to exit after
// shutdown is signalled. Defaults to 5s. Exceeding the timeout causes Start to
// return with context.DeadlineExceeded aggregated into its error. A zero or
// negative d waits with no limit.
func WithTimeout(d time.Duration) Option {
	return func(o *managerOpts) { o.timeout = d }
}

// WithLogger configures structured logging. Defaults to [Nop].
func WithLogger(l Logger) Option {
	return func(o *managerOpts) {
		if l == nil {
			l = Nop()
		}
		o.log = l
	}
}

// WithMaxAttempts caps the total number of times a failing plugin will be
// run. A value of 1 (the default) means run once with no retries; 2 means
// run and retry once on failure; and so on. Non-positive values are treated
// as 1. A plugin can return retry.Permanent(err) to stop retries early.
func WithMaxAttempts(n int) Option {
	return func(o *managerOpts) { o.maxAttempts = n }
}

// WithBackoff sets the retry backoff function. Defaults to [DefaultBackoff].
func WithBackoff(fn BackoffFunc) Option {
	return func(o *managerOpts) {
		if fn == nil {
			fn = DefaultBackoff
		}
		o.backoff = fn
	}
}
