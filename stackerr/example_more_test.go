package stackerr_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/hay-kot/appkit/stackerr"
)

func fixedPath(name string) func() {
	stackerr.OverrideCleaner = func(string) string { return name }
	return func() { stackerr.OverrideCleaner = nil }
}

func ExampleNew() {
	err := stackerr.New("user %d not found", 42)

	fmt.Println(err)
	fmt.Println(stackerr.IsTraceable(err))
	// Output:
	// user 42 not found
	// true
}

func ExampleWrap() {
	cause := fs.ErrNotExist
	err := stackerr.Wrap(cause)

	// The message is the cause's message and errors.Is still matches.
	fmt.Println(err)
	fmt.Println(errors.Is(err, fs.ErrNotExist))
	fmt.Println(stackerr.Wrap(nil) == nil)
	// Output:
	// file does not exist
	// true
	// true
}

func ExampleWrapf_nil() {
	err := stackerr.Wrapf(nil, "save user")
	fmt.Println(err == nil)
	// Output:
	// true
}

func ExampleWrapf_errorsAs() {
	cause := &fs.PathError{Op: "open", Path: "app.yaml", Err: fs.ErrNotExist}
	err := stackerr.Wrapf(cause, "load config")

	var pathErr *fs.PathError
	fmt.Println(err)
	fmt.Println(errors.As(err, &pathErr), pathErr.Path)
	// Output:
	// load config
	// true app.yaml
}

func ExampleIsTraceable() {
	plain := errors.New("plain")

	fmt.Println(stackerr.IsTraceable(plain))
	fmt.Println(stackerr.IsTraceable(fmt.Errorf("outer: %w", stackerr.New("inner"))))
	fmt.Println(stackerr.IsTraceable(nil))
	// Output:
	// false
	// true
	// false
}

func ExampleAnnotate() {
	defer fixedPath("users.go")()

	err := stackerr.Annotate("100% done")

	// Drop the "users.go:NN " prefix so the output does not depend on line numbers.
	_, rest, _ := strings.Cut(err.Error(), " ")
	fmt.Println(rest)
	fmt.Println(stackerr.IsTraceable(err))
	// Output:
	// ExampleAnnotate: 100% done
	// false
}

func ExampleAnnotatef_emptyFormat() {
	fmt.Println(stackerr.Annotatef("") == nil)
	fmt.Println(stackerr.Annotate("") == nil)
	// Output:
	// true
	// false
}

func ExampleOverrideCleaner() {
	defer fixedPath("app/users.go")()

	data, err := stackerr.TraceData(stackerr.New("boom"))
	if err != nil {
		panic(err)
	}

	fmt.Println(data.File)
	// Output:
	// app/users.go
}

func ExampleRelativeCleaner() {
	cwd, err := os.Getwd()
	if err != nil {
		panic(err)
	}
	clean := stackerr.RelativeCleaner()

	inside := filepath.Join(cwd, "internal", "users.go")
	outside := filepath.Join(filepath.Dir(cwd), "elsewhere", "users.go")

	fmt.Println(clean(inside))
	fmt.Println(clean(outside) == filepath.ToSlash(outside))
	// Output:
	// internal/users.go
	// true
}

func ExampleStackTraceData_Loc() {
	defer fixedPath("svc.go")()

	data, err := stackerr.TraceData(stackerr.New("boom"))
	if err != nil {
		panic(err)
	}

	loc := data.Loc()
	fmt.Println(strings.HasPrefix(loc, "svc.go:"))
	fmt.Println(strings.HasSuffix(loc, ".ExampleStackTraceData_Loc"))
	// Output:
	// true
	// true
}

func ExampleTraceData_notTraceable() {
	data, err := stackerr.TraceData(errors.New("plain"))

	fmt.Println(data == nil)
	fmt.Println(err)
	// Output:
	// true
	// error is not traceable
}

func ExampleTraceData_wrapped() {
	// TraceData finds the first traceable error, even under a plain wrapper.
	err := fmt.Errorf("service: %w", stackerr.Wrap(errors.New("db down")))

	data, terr := stackerr.TraceData(err)
	if terr != nil {
		panic(terr)
	}
	fmt.Println(data.Message)
	fmt.Println(data.Cause)
	// Output:
	// db down
	// db down
}

func ExampleTraceString_joined() {
	err := errors.Join(
		stackerr.New("first failure"),
		stackerr.Wrapf(errors.New("disk full"), "second failure"),
	)

	out := stackerr.TraceString(err)
	fmt.Println(strings.Count(out, "trace error: "))
	fmt.Println(strings.Contains(out, "disk full"))
	// Output:
	// 2
	// true
}

func ExampleMarshalStack() {
	defer fixedPath("svc.go")()

	err := stackerr.Wrap(errors.New("db down"))

	raw, mErr := json.Marshal(stackerr.MarshalStack(err))
	if mErr != nil {
		panic(mErr)
	}

	var frames []map[string]any
	if uErr := json.Unmarshal(raw, &frames); uErr != nil {
		panic(uErr)
	}

	// The first frame is the traceable error with its location. The next
	// frame is the plain cause, with a message only.
	for _, f := range frames {
		_, hasSource := f["source"]
		fmt.Println(f["error"], hasSource)
	}
	// Output:
	// db down true
	// db down false
}
