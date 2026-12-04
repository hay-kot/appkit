package errtrace

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

func joinedErrors() map[string]error {
	a := New("first failure")
	b := Wrapf(errors.New("disk full"), "second failure")
	return map[string]error{
		"errors.Join":  errors.Join(a, b),
		"multi %w":     fmt.Errorf("both: %w, %w", a, b),
		"wrapped join": Wrapf(errors.Join(a, b), "outer"),
	}
}

func TestTraceString_WalksJoinedErrors(t *testing.T) {
	for name, err := range joinedErrors() {
		t.Run(name, func(t *testing.T) {
			got := TraceString(err)
			for _, want := range []string{"first failure\n", "second failure\n", "disk full"} {
				if !strings.Contains(got, want) {
					t.Errorf("missing %q in:\n%s", want, got)
				}
			}
			if n := strings.Count(got, "trace error: "); n < 2 {
				t.Errorf("want a trace entry per joined error, got %d in:\n%s", n, got)
			}
			if strings.Contains(got, "()"+"\x1b") {
				t.Errorf("branch glued onto previous function line:\n%s", got)
			}
		})
	}
}

func TestMarshalStack_WalksJoinedErrors(t *testing.T) {
	for name, err := range joinedErrors() {
		t.Run(name, func(t *testing.T) {
			frames, _ := MarshalStack(err).([]frame)
			var traced []string
			for _, f := range frames {
				if f.Function != "" {
					traced = append(traced, f.Error)
				}
			}
			for _, want := range []string{"first failure", "second failure"} {
				if !contains(traced, want) {
					t.Errorf("no traced frame %q in %+v", want, frames)
				}
			}
		})
	}
}

func TestMarshalStack_DepthFirstOrder(t *testing.T) {
	a := Wrapf(errors.New("a cause"), "a")
	b := New("b")
	frames, _ := MarshalStack(errors.Join(a, b)).([]frame)

	var got []string
	for _, f := range frames {
		got = append(got, f.Error)
	}
	want := []string{"a\nb", "a", "a cause", "b"}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("frames = %q, want %q", got, want)
	}
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}
