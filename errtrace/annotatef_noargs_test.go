package errtrace

import (
	"strings"
	"testing"
)

func TestAnnotatef_NoArgsReturnsError(t *testing.T) {
	err := Annotatef("not found")
	if err == nil {
		t.Fatal("Annotatef with no args returned nil")
	}
	if !strings.HasSuffix(err.Error(), " TestAnnotatef_NoArgsReturnsError: not found") {
		t.Errorf("got %q", err.Error())
	}
}

func TestAnnotatef_EmptyFormatReturnsNil(t *testing.T) {
	if err := Annotatef(""); err != nil {
		t.Errorf("want nil for empty format, got %v", err)
	}
}
