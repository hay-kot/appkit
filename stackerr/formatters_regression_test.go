package stackerr

import (
	"os"
	"testing"
)

func TestRelativeCleaner_PathOutsideCwdUnchanged(t *testing.T) {
	OverrideCleaner = RelativeCleaner()
	defer func() { OverrideCleaner = nil }()

	const path = "/outside/cwd/file.go"
	if got := cleanGoPath(path); got != path {
		t.Fatalf("cleanGoPath(%q) = %q, want unchanged", path, got)
	}
}

func TestRelativeCleaner_PathInsideCwd(t *testing.T) {
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}

	got := RelativeCleaner()(wd + "/pkg/file.go")
	if got != "pkg/file.go" {
		t.Fatalf("got %q, want %q", got, "pkg/file.go")
	}
}

func TestRelativeCleaner_SiblingPrefixUnchanged(t *testing.T) {
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}

	path := wd + "-other/file.go"
	if got := RelativeCleaner()(path); got != path {
		t.Fatalf("RelativeCleaner()(%q) = %q, want unchanged", path, got)
	}
}

func TestRelativeCleaner_RootCwd(t *testing.T) {
	t.Chdir("/")

	if got := RelativeCleaner()("/app/main.go"); got != "app/main.go" {
		t.Fatalf("got %q, want %q", got, "app/main.go")
	}
}
