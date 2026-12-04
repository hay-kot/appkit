package stackerr_test

import (
	"errors"
	"fmt"

	"github.com/hay-kot/appkit/stackerr"
)

func createUser() error {
	err := errors.New("user with id 1 already exists")
	return stackerr.Wrapf(err, "error writing to database")
}

func ExampleWrapf() {
	err := stackerr.Wrapf(createUser(), "error creating user")

	fmt.Println(err)
	fmt.Println(stackerr.IsTraceable(err))
	// Output:
	// error creating user
	// true
}

func ExampleTraceString() {
	err := fmt.Errorf("service: %w", createUser())

	// TraceString renders every traceable frame with its file, line, and
	// function, using ANSI colors for terminal output.
	fmt.Print(stackerr.TraceString(err))
}

func ExampleTraceData() {
	data, err := stackerr.TraceData(createUser())
	if err != nil {
		panic(err)
	}

	fmt.Println(data.Message)
	fmt.Println(data.Cause)
	// Output:
	// error writing to database
	// user with id 1 already exists
}

func ExampleAnnotatef() {
	stackerr.OverrideCleaner = func(string) string { return "users.go" }
	defer func() { stackerr.OverrideCleaner = nil }()

	err := stackerr.Annotatef("create user: %w", errors.New("duplicate key"))
	fmt.Println(err)
	// Output:
	// users.go:50 ExampleAnnotatef: create user: duplicate key
}
