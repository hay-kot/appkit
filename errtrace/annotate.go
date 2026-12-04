package errtrace

import (
	"errors"
	"fmt"
	"runtime"
)

// Annotate is a lighter version of New and a drop in replacement for errors.New.
// Instead of returning a traceable error it returns a standard error which is prefixed
// with the file, line number, and function name of the caller of Annotate, in the
// form "file:line Func: message". s is used as-is, not as a format string.
func Annotate(s string) error {
	pc, file, line, ok := runtime.Caller(1)
	if !ok {
		return errors.New(s)
	}

	fn := runtime.FuncForPC(pc)
	if fn == nil {
		return errors.New(s)
	}

	return fmt.Errorf("%s:%d %s: %s", cleanGoPath(file), line, trimFuncName(fn.Name()), s)
}

// Annotatef is a lighter version of Wrapf and a drop in replacement for fmt.Errorf.
// Instead of returning a traceable error it returns a standard error which is prefixed
// with the file, line number, and function name of the caller of Annotatef, in the
// form "file:line Func: message".
//
// This is useful for annotating errors with additional file/line context, but without
// the overhead of a traceable error. Using Annotatef is more appropriate for errors created
// by 'library' type code within your project.
//
// Example:
//
//	err := Annotatef("users prefix: %w", errors.New("wrapped error text"))
//	println(err.Error())
//	// output: relative/path/filename.go:41 CreateUser: users prefix: wrapped error text
//
// Note:
//   - If the first argument is an empty string Annotatef will return nil.
//   - If the args slice is empty Annotatef will return nil.
func Annotatef(s string, args ...any) error {
	if s == "" || len(args) == 0 {
		return nil
	}

	pc, file, line, ok := runtime.Caller(1)
	if !ok {
		return fmt.Errorf(s, args...)
	}

	fn := runtime.FuncForPC(pc)
	if fn == nil {
		return fmt.Errorf(s, args...)
	}

	return fmt.Errorf("%s:%d %s: "+s, append([]any{cleanGoPath(file), line, trimFuncName(fn.Name())}, args...)...)
}
