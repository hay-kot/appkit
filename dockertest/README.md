# dockertest

```go
import "github.com/hay-kot/appkit/dockertest"
```

dockertest starts Docker containers for Go tests. It shells out to the `docker` CLI with `os/exec` instead of using the Docker API, so it adds no dependencies. You give it an image, ports and a readiness check. It gives you a container handle and removes the container when the test ends.

Runnable versions of the snippets here are in [`example_test.go`](./example_test.go). They need a docker daemon, so `go test` compiles them but does not run them.

## Quick start

```go
func TestRedis(t *testing.T) {
	c := dockertest.Start(t, dockertest.Options{
		Image: "redis:7-alpine",
		Ports: []string{"6379/tcp"},
		Wait:  dockertest.WaitForListeningPort("6379/tcp"),
	})

	addr, err := c.Endpoint(context.Background(), "6379/tcp") // "127.0.0.1:49153"
	if err != nil {
		t.Fatal(err)
	}
	// connect a client to addr
}
```

`Start` fails the test if the container cannot start or does not become ready. It registers `Terminate` with `t.Cleanup`, so you write no teardown.

Three ways to start a container:

| Function | Use it when |
| --- | --- |
| `Start(tb, opts)` | You have a `testing.TB`. Cleanup is automatic. |
| `StartMain(opts)` | You are in `TestMain`. It returns the container and an `exit` function that terminates the container and calls `os.Exit`. |
| `Run(ctx, opts)` | You want full control. You call `Terminate` yourself. |

```go
var testDB *dockertest.Container

func TestMain(m *testing.M) {
	var exit func(int)
	testDB, exit = dockertest.StartMain(dockertest.Options{Image: "redis:7-alpine"})
	exit(m.Run())
}
```

`StartMain` prints the error to stderr and exits with code 1 if the container fails.

## Options

| Field | Type | Meaning |
| --- | --- | --- |
| `Image` | `string` | Image reference. Required. |
| `Name` | `string` | Container name. Empty means `appkit-<random hex>`. |
| `Env` | `map[string]string` | Environment variables. |
| `Cmd` | `[]string` | Replaces the image's default command. |
| `Ports` | `[]string` | Container ports to publish, `"5432"` or `"5432/tcp"`. A bare port means `/tcp`. |
| `Labels` | `map[string]string` | Extra labels. `LabelKey=1` is always added. |
| `Wait` | `Wait` | Readiness check. Nil means return as soon as `docker run` returns. |
| `Platform` | `string` | Passed as `--platform`, for example `linux/amd64` on an arm64 host. |
| `BindHost` | `string` | Host interface for published ports. Default `127.0.0.1`. |

## Readiness

`Run` and `Start` return only after `Wait.WaitReady` succeeds or the context ends. If the wait fails, `Run` removes the container and returns the error.

| Constructor | Ready when | Defaults |
| --- | --- | --- |
| `WaitForListeningPort(port)` | A TCP dial to the mapped host port works and the peer does not close the connection at once | poll 200ms, dial timeout 1s |
| `WaitForLog(pattern)` | A log line matches the regexp (one match) | |
| `WaitForHTTP(port, path, status)` | `GET` returns the status code | poll 200ms, request timeout 1s, path `/`, status 200 |
| `WaitForExec(cmd...)` | `docker exec` of the command exits 0 | poll 200ms |
| `WaitAll(waits...)` | Every wait succeeds, run in order | |
| `WaitFunc(fn)` | Your function returns nil | |

The constructors return structs (`ListeningPortWait`, `LogWait`, `HTTPWait`, `ExecWait`, `AllWait`). Build the struct yourself to change the intervals, or to set `LogWait.Occurrences` to wait for more than one match. `WaitFunc` adapts a function to the `Wait` interface. Write your own `Wait` for protocol-level checks such as a SQL ping.

`WaitForLog` panics on an invalid pattern, like `regexp.MustCompile`. Build a `LogWait` with your own `*regexp.Regexp` if the pattern comes from outside.

`WaitForListeningPort` needs the port in `Ports`. A plain dial is not enough: Docker's port proxy accepts every connection on a published port, then drops it if nothing listens in the container. The wait reads for up to 250ms and treats an immediate close as not ready. A server that stays silent counts as ready.

## Networking

- Docker publishes each entry in `Ports` on `BindHost` with an ephemeral host port. `MappedPort` returns that port as a string. `Endpoint` returns `host:port`. `Host` returns the bind host, or `127.0.0.1` when `BindHost` is empty.
- `MappedPort` and `Endpoint` accept `"5432"` or `"5432/tcp"`. They fail for a port you did not publish.
- Set `BindHost` to `"0.0.0.0"` when the tests run in a container and need to reach published ports on the Docker host. `Host` and `Endpoint` then use `0.0.0.0`.
- IPv6 bind hosts such as `::1` work. `Run` adds the brackets that `docker -p` needs.
- In Docker-in-Docker, the host's loopback is often not reachable. Use `InternalIP` and dial the container port, not the mapped port.

```go
ip, err := c.InternalIP(ctx)
addr := net.JoinHostPort(ip, "6379")
```

With several networks, `InternalIP` returns the first non-empty address, ordered by network name.

## Running commands and reading logs

`Exec` runs a command with `docker exec`. A command that fails is not a Go error: read `ExecResult.ExitCode`, `Stdout` and `Stderr`. `err` is non-nil only if the docker CLI cannot start or the context ends first.

`Logs` returns a reader that follows the container's stdout and stderr until you call `Close` or cancel the context. It does not stop at the end of current output.

## Cleanup and lifetime

- `Terminate` runs `docker rm -f`. Calling it twice is safe. It returns an error only if the docker CLI fails.
- `Start` runs `Terminate` with a background context in `t.Cleanup` and logs a failure with `t.Logf`.
- `Start` limits `Run` by the test deadline, so a stuck daemon does not hang the test.
- If `docker run` fails after it created the container, `Run` removes it by container ID. It never removes by name, because after a name conflict the name belongs to another container.
- Every container has the label `appkit.dockertest=1` (`LabelKey`). Use it to remove containers left by a crashed run:

```sh
docker ps -aq --filter label=appkit.dockertest=1 | xargs -r docker rm -f
```

## Gotchas

- `docker` must be on `PATH` and the daemon must be running. dockertest has no skip logic: if docker is missing, `Start` fails the test. Check `docker version` in `TestMain` and skip yourself if you want that.
- `Start` is for the test goroutine, because it calls `tb.Fatalf` on error. Use `Run` from other goroutines.
- Reading a port you did not list in `Options.Ports` returns an error.
- `Name` must be unique on the daemon. A name conflict fails the run and leaves the existing container alone. Leave `Name` empty in parallel tests.
- `WaitForLog` reads the log from the start, so a line printed before the wait began still matches.
- Pick small images and pin tags. Pulls count against the context deadline.

## API

```go
const LabelKey = "appkit.dockertest"

func Run(ctx context.Context, opts Options) (*Container, error)
func Start(tb testing.TB, opts Options) *Container
func StartMain(opts Options) (*Container, func(code int))

type Options struct {
	Image    string
	Name     string
	Env      map[string]string
	Cmd      []string
	Ports    []string
	Labels   map[string]string
	Wait     Wait
	Platform string
	BindHost string
}

type Container struct {
	ID   string
	Name string
}

func (c *Container) Host() string
func (c *Container) InternalIP(ctx context.Context) (string, error)
func (c *Container) MappedPort(ctx context.Context, containerPort string) (string, error)
func (c *Container) Endpoint(ctx context.Context, containerPort string) (string, error)
func (c *Container) Exec(ctx context.Context, cmd ...string) (ExecResult, error)
func (c *Container) Logs(ctx context.Context) (io.ReadCloser, error)
func (c *Container) Terminate(ctx context.Context) error

type ExecResult struct {
	Stdout   []byte
	Stderr   []byte
	ExitCode int
}

type Wait interface {
	WaitReady(ctx context.Context, c *Container) error
}

type WaitFunc func(ctx context.Context, c *Container) error
func (f WaitFunc) WaitReady(ctx context.Context, c *Container) error

func WaitForListeningPort(containerPort string) *ListeningPortWait
func WaitForLog(pattern string) *LogWait
func WaitForHTTP(containerPort, path string, want int) *HTTPWait
func WaitForExec(cmd ...string) *ExecWait
func WaitAll(waits ...Wait) *AllWait

type ListeningPortWait struct {
	ContainerPort string
	PollInterval  time.Duration
	DialTimeout   time.Duration
}

type LogWait struct {
	Pattern     *regexp.Regexp
	Occurrences int
}

type HTTPWait struct {
	ContainerPort string
	Path          string
	Status        int
	PollInterval  time.Duration
	Timeout       time.Duration
}

type ExecWait struct {
	Cmd          []string
	PollInterval time.Duration
}

type AllWait struct {
	Waits []Wait
}

// Each wait struct has: WaitReady(ctx context.Context, c *Container) error
func (w *ListeningPortWait) WaitReady(ctx context.Context, c *Container) error
func (w *LogWait) WaitReady(ctx context.Context, c *Container) error
func (w *HTTPWait) WaitReady(ctx context.Context, c *Container) error
func (w *ExecWait) WaitReady(ctx context.Context, c *Container) error
func (w *AllWait) WaitReady(ctx context.Context, c *Container) error
```
