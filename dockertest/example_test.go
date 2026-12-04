package dockertest_test

import (
	"context"
	"fmt"
	"net"
	"regexp"
	"testing"
	"time"

	"github.com/hay-kot/appkit/dockertest"
)

const postgresImage = "postgres:17"

var postgresEnv = map[string]string{"POSTGRES_PASSWORD": "test"}

// These examples need a running docker daemon, so they have no Output
// comment: go test compiles them but does not run them.

func Example() {
	var t *testing.T // the *testing.T of your test

	c := dockertest.Start(t, dockertest.Options{
		Image: "redis:7-alpine",
		Ports: []string{"6379/tcp"},
		Wait:  dockertest.WaitForListeningPort("6379/tcp"),
	})

	addr, err := c.Endpoint(context.Background(), "6379/tcp")
	if err != nil {
		t.Fatal(err)
	}
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	// The container is removed when the test ends.
}

func ExampleRun() {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()

	c, err := dockertest.Run(ctx, dockertest.Options{
		Image: postgresImage,
		Env:   postgresEnv,
		Ports: []string{"5432"},
		Wait:  dockertest.WaitForListeningPort("5432"),
	})
	if err != nil {
		fmt.Println(err)
		return
	}
	defer func() { _ = c.Terminate(context.Background()) }()

	port, err := c.MappedPort(ctx, "5432")
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Printf("postgres://postgres:test@%s:%s/postgres?sslmode=disable\n", c.Host(), port)
}

func ExampleStartMain() {
	// In a _test.go file:
	//
	//	var testDB *dockertest.Container
	//
	//	func TestMain(m *testing.M) {
	//		var exit func(int)
	//		testDB, exit = dockertest.StartMain(dockertest.Options{
	//			Image: "redis:7-alpine",
	//			Ports: []string{"6379"},
	//			Wait:  dockertest.WaitForListeningPort("6379"),
	//		})
	//		exit(m.Run())
	//	}
	c, exit := dockertest.StartMain(dockertest.Options{
		Image: "redis:7-alpine",
		Ports: []string{"6379"},
		Wait:  dockertest.WaitForListeningPort("6379"),
	})
	fmt.Println(c.Name)
	exit(0)
}

func ExampleWaitForLog() {
	var t *testing.T

	dockertest.Start(t, dockertest.Options{
		Image: "hashicorp/http-echo:0.2.3",
		Cmd:   []string{"-text=hello"},
		Wait:  dockertest.WaitForLog("Server is listening"),
	})
}

func ExampleLogWait() {
	var t *testing.T

	// Wait for the second "ready" line, for example from a restart during init.
	dockertest.Start(t, dockertest.Options{
		Image: postgresImage,
		Env:   postgresEnv,
		Wait: &dockertest.LogWait{
			Pattern:     regexp.MustCompile(`ready to accept connections`),
			Occurrences: 2,
		},
	})
}

func ExampleWaitForHTTP() {
	var t *testing.T

	dockertest.Start(t, dockertest.Options{
		Image: "hashicorp/http-echo:0.2.3",
		Cmd:   []string{"-text=hello"},
		Ports: []string{"5678"},
		Wait:  dockertest.WaitForHTTP("5678", "/", 200),
	})
}

func ExampleWaitForExec() {
	var t *testing.T

	dockertest.Start(t, dockertest.Options{
		Image: postgresImage,
		Env:   postgresEnv,
		Wait:  dockertest.WaitForExec("pg_isready", "-U", "postgres"),
	})
}

func ExampleWaitAll() {
	var t *testing.T

	dockertest.Start(t, dockertest.Options{
		Image: postgresImage,
		Env:   postgresEnv,
		Ports: []string{"5432"},
		Wait: dockertest.WaitAll(
			dockertest.WaitForListeningPort("5432"),
			dockertest.WaitForExec("pg_isready", "-U", "postgres"),
		),
	})
}

func ExampleWaitFunc() {
	var t *testing.T

	dockertest.Start(t, dockertest.Options{
		Image: "redis:7-alpine",
		Wait: dockertest.WaitFunc(func(ctx context.Context, c *dockertest.Container) error {
			for {
				res, err := c.Exec(ctx, "redis-cli", "ping")
				if err == nil && res.ExitCode == 0 {
					return nil
				}
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-time.After(200 * time.Millisecond):
				}
			}
		}),
	})
}

func ExampleContainer_Exec() {
	var t *testing.T
	ctx := context.Background()

	c := dockertest.Start(t, dockertest.Options{
		Image: "alpine:3.20",
		Cmd:   []string{"sleep", "600"},
	})

	res, err := c.Exec(ctx, "sh", "-c", "echo hi; exit 3")
	if err != nil {
		t.Fatal(err) // docker could not run, or ctx ended
	}
	// A failing command is not an error: check ExitCode.
	fmt.Println(res.ExitCode, string(res.Stdout))
}

func ExampleContainer_Logs() {
	var t *testing.T
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	c := dockertest.Start(t, dockertest.Options{
		Image: "hashicorp/http-echo:0.2.3",
		Cmd:   []string{"-text=hello"},
	})

	rc, err := c.Logs(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rc.Close() }()
	// Logs follows new output, so read until you see what you need,
	// then Close.
}

func ExampleContainer_InternalIP() {
	var t *testing.T
	ctx := context.Background()

	c := dockertest.Start(t, dockertest.Options{
		Image: "redis:7-alpine",
		Wait:  dockertest.WaitForExec("redis-cli", "ping"),
	})

	// Docker-in-Docker: dial the container directly on its own port.
	ip, err := c.InternalIP(ctx)
	if err != nil {
		t.Fatal(err)
	}
	fmt.Println(net.JoinHostPort(ip, "6379"))
}

func ExampleOptions() {
	// BindHost "0.0.0.0" exposes published ports to other containers
	// that reach the Docker host.
	_ = dockertest.Options{
		Image:    postgresImage,
		Name:     "my-postgres",
		Env:      postgresEnv,
		Cmd:      []string{"postgres", "-c", "fsync=off"},
		Ports:    []string{"5432/tcp"},
		Labels:   map[string]string{"team": "data"},
		Platform: "linux/amd64",
		BindHost: "0.0.0.0",
		Wait:     dockertest.WaitForListeningPort("5432/tcp"),
	}
}
