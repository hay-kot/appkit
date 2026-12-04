package stackerr

import (
	"errors"
	"fmt"
	"log/slog"
	"strings"
)

type stacktrace struct {
	message  string
	cause    error
	file     string
	function string
	line     int
}

func (st *stacktrace) Error() string {
	return st.message
}

func (st *stacktrace) Unwrap() error {
	return st.cause
}

// LogValue logs the error as a group with its message and its stack, so any
// slog handler records the trace, including adapters such as
// zerolog.NewSlogHandler. It applies when the logged error is the traceable
// error itself, as with stackerr.Wrap(err) returned from a handler. A
// traceable error wrapped by a non-traceable one, such as fmt.Errorf with %w,
// logs as plain error text.
func (st *stacktrace) LogValue() slog.Value {
	return slog.GroupValue(
		slog.String("msg", st.message),
		slog.Any("stack", MarshalStack(st)),
	)
}

func red(s string) string  { return "\033[31m" + s + "\033[0m" }
func bold(s string) string { return "\033[1m" + s + "\033[0m" }

// multiUnwrapper is implemented by errors.Join and by fmt.Errorf with more
// than one %w verb.
type multiUnwrapper interface {
	Unwrap() []error
}

func stringer(err error) string {
	str := strings.Builder{}
	writeTrace(&str, err, false)
	return str.String()
}

// writeTrace writes err and its causes depth-first. afterTraceable is true when
// the previous entry was a traceable error, which already printed err's text
// after its "->".
func writeTrace(str *strings.Builder, err error, afterTraceable bool) {
	const indent = "    "

	for err != nil {
		traceable, ok := err.(*stacktrace) //nolint:errorlint
		if !ok {
			if !afterTraceable {
				str.WriteString(red(bold("error: ")))
				str.WriteRune('\n')
				str.WriteString(indent)
				str.WriteString(err.Error())
				str.WriteRune('\n')
			}
			afterTraceable = false

			if multi, ok := err.(multiUnwrapper); ok { //nolint:errorlint
				for _, e := range multi.Unwrap() {
					// A trace with no cause ends without a newline.
					if str.Len() > 0 && !strings.HasSuffix(str.String(), "\n") {
						str.WriteRune('\n')
					}
					writeTrace(str, e, false)
				}
				return
			}

			err = errors.Unwrap(err)
			continue
		}

		afterTraceable = true

		str.WriteString(red(bold("trace error: ")))

		str.WriteString(traceable.message)
		str.WriteRune('\n')

		// File and line numbers
		str.WriteString(indent)
		str.WriteString(traceable.file)
		str.WriteRune(':')
		fmt.Fprintf(str, "%d", traceable.line)

		// Function
		str.WriteRune('\n')
		str.WriteString(indent)
		str.WriteString(indent)
		str.WriteString(traceable.function)
		str.WriteString("()")

		if traceable.cause != nil {
			str.WriteString(" -> ")
			str.WriteString(traceable.cause.Error())
			str.WriteRune('\n')
		}

		err = traceable.cause
	}
}

func (st *stacktrace) String() string {
	return stringer(st)
}

// StackTraceData contains the data of a stacktrace. It is returned by TraceData.
// It is not meant to be used directly, but rather to be used by other packages.
type StackTraceData struct {
	Message  string // The message of the error
	File     string // The file of the caller of New, Wrap, or Wrapf
	Function string // The function of the caller of New, Wrap, or Wrapf
	Line     int    // The line number of the caller of New, Wrap, or Wrapf
	Cause    error  // The error wrapped by Wrap or Wrapf; nil for New
}

// Loc returns a formatted string that contains the file, function and line number of the caller of New, Wrap, or Wrapf.
//
// Example: "main.go:42 main.main"
func (s *StackTraceData) Loc() string {
	return fmt.Sprintf("%s:%d %s", s.File, s.Line, s.Function)
}

// TraceData returns the file, function and line number of the caller of New, Wrap, or Wrapf.
func TraceData(err error) (*StackTraceData, error) {
	if !IsTraceable(err) {
		return nil, errors.New("error is not traceable")
	}

	trace := &stacktrace{}
	ok := errors.As(err, &trace)
	if !ok {
		return nil, errors.New("error is not traceable")
	}

	return &StackTraceData{
		Message:  trace.message,
		File:     trace.file,
		Function: trace.function,
		Line:     trace.line,
		Cause:    trace.cause,
	}, nil
}

// TraceString returns a string representation of the error and all its causes.
// It walks errors.Join and multi-%w errors depth-first.
func TraceString(err error) string {
	return stringer(err)
}

// frame is used purely for marshalling the stacktrace to JSON.
// for the MarshalStack function.
type frame struct {
	Error    string `json:"error,omitempty"`
	Source   string `json:"source,omitempty"`
	Line     int    `json:"line,omitempty"`
	Function string `json:"func,omitempty"`
}

// MarshalStack implements a custom JSON marshaller for errors that are traceable.
// This was implemented for use within github.com/rs/zerolog package.
//
// It returns one frame per error in err's tree, depth-first, so the errors
// inside errors.Join or a multi-%w fmt.Errorf each get their own frames.
func MarshalStack(err error) any {
	return appendFrames(nil, err)
}

func appendFrames(frames []frame, err error) []frame {
	for err != nil {
		traceable, ok := err.(*stacktrace) //nolint:errorlint
		if ok {
			frames = append(frames, frame{
				Error:    traceable.message,
				Source:   traceable.file,
				Line:     traceable.line,
				Function: traceable.function,
			})
		} else {
			// append the error for context
			frames = append(frames, frame{Error: err.Error()})
		}

		if multi, ok := err.(multiUnwrapper); ok { //nolint:errorlint
			for _, e := range multi.Unwrap() {
				frames = appendFrames(frames, e)
			}
			return frames
		}

		err = errors.Unwrap(err)
	}

	return frames
}
