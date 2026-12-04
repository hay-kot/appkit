package errtrace

import (
	"strings"
	"testing"
)

func TestAnnotate_PercentInMessage(t *testing.T) {
	err := Annotate("disk 100% full")
	if !strings.HasSuffix(err.Error(), " TestAnnotate_PercentInMessage: disk 100% full") {
		t.Fatalf("got %q", err.Error())
	}
}
