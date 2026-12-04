package dockertest

import (
	"context"
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// fakeDocker puts a shell script named docker first on PATH. The script sees
// $LOG, the path of a file it may append to; fakeDocker returns that path.
func fakeDocker(t *testing.T, script string) string {
	t.Helper()
	dir := t.TempDir()
	logPath := filepath.Join(dir, "calls.log")
	body := "#!/bin/sh\nLOG=" + logPath + "\n" + script
	if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return logPath
}

func readLog(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return string(b)
}

// failingRunScript records every invocation. For "run" it writes cid to the
// --cidfile path (when cid is non-empty) and then exits 1.
func failingRunScript(cid string) string {
	return `echo "$@" >> "$LOG"
if [ "$1" = run ]; then
  while [ $# -gt 0 ]; do
    if [ "$1" = --cidfile ] && [ -n "` + cid + `" ]; then printf ` + cid + ` > "$2"; fi
    shift
  done
  echo "docker: Error response from daemon: boom" >&2
  exit 1
fi
`
}

func TestRun_FailedRunDoesNotRemoveByName(t *testing.T) {
	logPath := fakeDocker(t, failingRunScript(""))

	_, err := Run(context.Background(), Options{Image: "img", Name: "taken"})
	if err == nil {
		t.Fatal("expected error")
	}
	for _, line := range strings.Split(readLog(t, logPath), "\n") {
		if strings.HasPrefix(line, "rm ") {
			t.Fatalf("failed run issued %q; it must not remove a container it did not create", line)
		}
	}
}

func TestRun_FailedRunRemovesCreatedContainerByID(t *testing.T) {
	logPath := fakeDocker(t, failingRunScript("abc123"))

	_, err := Run(context.Background(), Options{Image: "img", Name: "mine"})
	if err == nil {
		t.Fatal("expected error")
	}
	if calls := readLog(t, logPath); !strings.Contains(calls, "rm -f abc123") {
		t.Fatalf("expected rm -f abc123, calls:\n%s", calls)
	}
}

// containerFor returns a Container whose "80/tcp" resolves to ln's port
// without a docker call.
func containerFor(t *testing.T, ln net.Listener) *Container {
	t.Helper()
	_, port, err := net.SplitHostPort(ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	return &Container{Name: "x", host: "127.0.0.1", ports: map[string]string{"80/tcp": port}}
}

// serve accepts connections on a loopback listener and hands each to handle.
func serve(t *testing.T, handle func(net.Conn)) net.Listener {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go handle(conn)
		}
	}()
	return ln
}

func TestListeningPortWait_AcceptThenCloseIsNotReady(t *testing.T) {
	ln := serve(t, func(conn net.Conn) { _ = conn.Close() })

	ctx, cancel := context.WithTimeout(context.Background(), 700*time.Millisecond)
	defer cancel()
	err := WaitForListeningPort("80").WaitReady(ctx, containerFor(t, ln))
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("got %v, want DeadlineExceeded", err)
	}
}

func TestListeningPortWait_SilentServerIsReady(t *testing.T) {
	ln := serve(t, func(conn net.Conn) {
		defer func() { _ = conn.Close() }()
		_, _ = io.Copy(io.Discard, conn)
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := WaitForListeningPort("80").WaitReady(ctx, containerFor(t, ln)); err != nil {
		t.Fatalf("WaitReady: %v", err)
	}
}

func TestLogWait_NoGoroutineLeakAfterMatch(t *testing.T) {
	// One write that holds the match plus more lines than the internal channel
	// buffers, so the scanner goroutine still has lines to send after the match.
	logs := filepath.Join(t.TempDir(), "logs")
	content := "ready\n" + strings.Repeat("line\n", 1000)
	if err := os.WriteFile(logs, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	fakeDocker(t, "cat "+logs+"; exec sleep 5\n")

	if err := WaitForLog("ready").WaitReady(context.Background(), &Container{Name: "x"}); err != nil {
		t.Fatal(err)
	}

	deadline := time.Now().Add(2 * time.Second)
	for {
		buf := make([]byte, 1<<20)
		stacks := string(buf[:runtime.Stack(buf, true)])
		if !strings.Contains(stacks, "(*LogWait).WaitReady.func") {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("LogWait scanner goroutine still running after WaitReady returned:\n%s", stacks)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestExec_CtxDoneReturnsError(t *testing.T) {
	fakeDocker(t, "exec sleep 5\n")

	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	res, err := (&Container{Name: "x"}).Exec(ctx, "true")
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Exec killed by ctx: err = %v, ExitCode = %d; want DeadlineExceeded", err, res.ExitCode)
	}
}

const noSuchContainerScript = "echo 'Error: No such container: x' >&2; exit 1\n"

func TestMappedPort_ErrorIncludesDockerStderr(t *testing.T) {
	fakeDocker(t, noSuchContainerScript)

	_, err := (&Container{Name: "x", ports: map[string]string{}}).MappedPort(context.Background(), "80")
	if err == nil || !strings.Contains(err.Error(), "No such container: x") {
		t.Fatalf("MappedPort error lost docker stderr: %v", err)
	}
}

func TestInternalIP_ErrorIncludesDockerStderr(t *testing.T) {
	fakeDocker(t, noSuchContainerScript)

	_, err := (&Container{Name: "x"}).InternalIP(context.Background())
	if err == nil || !strings.Contains(err.Error(), "No such container: x") {
		t.Fatalf("InternalIP error lost docker stderr: %v", err)
	}
}

func TestExecWait_KeepsInvokeError(t *testing.T) {
	t.Setenv("PATH", t.TempDir())

	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	err := WaitForExec("true").WaitReady(ctx, &Container{Name: "x"})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("got %v, want DeadlineExceeded", err)
	}
	if !errors.Is(err, exec.ErrNotFound) {
		t.Fatalf("ExecWait error lost the invoke error: %v", err)
	}
}

func TestEndpoint_IPv6BindHost(t *testing.T) {
	c := &Container{Name: "x", host: "::1", ports: map[string]string{"80/tcp": "32768"}}
	got, err := c.Endpoint(context.Background(), "80")
	if err != nil {
		t.Fatal(err)
	}
	if got != "[::1]:32768" {
		t.Fatalf("Endpoint = %q, want [::1]:32768", got)
	}
}

func TestRun_IPv6BindHostPublishArg(t *testing.T) {
	for _, bindHost := range []string{"::1", "[::1]"} {
		t.Run(bindHost, func(t *testing.T) {
			logPath := fakeDocker(t, `echo "$@" >> "$LOG"; echo abc123`+"\n")

			c, err := Run(context.Background(), Options{Image: "img", Ports: []string{"80"}, BindHost: bindHost})
			if err != nil {
				t.Fatal(err)
			}
			if calls := readLog(t, logPath); !strings.Contains(calls, "-p [::1]::80/tcp ") {
				t.Fatalf("expected -p [::1]::80/tcp, calls:\n%s", calls)
			}
			if c.Host() != "::1" {
				t.Fatalf("Host() = %q, want ::1", c.Host())
			}
		})
	}
}
