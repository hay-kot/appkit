package stackerr

import (
	"os"
	"path/filepath"
	"strings"
)

// OverrideCleaner is a function that can be set to rewrite the file paths recorded
// by New, Wrapf, Annotate, and the other functions in this package. When it is nil,
// the full file path is used. Set it to RelativeCleaner() to strip the current
// working directory instead.
//
// Set OverrideCleaner once at program startup, before any goroutine creates errors.
// It is read without synchronization, so writing it while errors are being created
// is a data race.
var OverrideCleaner func(path string) string

func cleanGoPath(path string) string {
	// clean full file path to relative path
	if OverrideCleaner != nil {
		return OverrideCleaner(path)
	}

	return path
}

// RelativeCleaner returns a function that can be used to clean the file path
// to a relative path. The returned function will remove the current working
// directory from the file path.
//
// Paths outside the current working directory are returned unchanged. If the
// current working directory cannot be determined, the returned function returns
// every path unchanged.
//
// Example:
//
//	stackerr.OverrideCleaner = stackerr.RelativeCleaner()
func RelativeCleaner() func(path string) string {
	cwd, err := os.Getwd()
	if err != nil {
		return func(path string) string { return path }
	}

	// runtime.Caller reports paths with '/' on every OS, so convert before
	// comparing with the OS-native cwd and convert the result back.
	return func(path string) string {
		rel, err := filepath.Rel(cwd, filepath.FromSlash(path))
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return path
		}
		return filepath.ToSlash(rel)
	}
}

func trimFuncName(name string) string {
	lastPeriod := 0

	for i := len(name) - 1; i >= 0; i-- {
		if name[i] == '.' {
			lastPeriod = i
		}
		if name[i] == '/' {
			return name[lastPeriod+1:]
		}
	}
	return name
}
