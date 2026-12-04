package dockertest

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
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
