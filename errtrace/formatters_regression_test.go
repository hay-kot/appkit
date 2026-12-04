package errtrace

import "testing"

func TestRelativeCleaner_PathOutsideCwdUnchanged(t *testing.T) {
	OverrideCleaner = RelativeCleaner()
	defer func() { OverrideCleaner = nil }()

	const path = "/outside/cwd/file.go"
	if got := cleanGoPath(path); got != path {
		t.Fatalf("cleanGoPath(%q) = %q, want unchanged", path, got)
	}
}
