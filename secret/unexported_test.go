package secret_test

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/hay-kot/appkit/secret"
)

// fmt cannot call methods on values in unexported fields, so redaction there
// depends on the Secret's own layout, not on String or Format.
func TestSecret_FmtUnexportedFieldRedacts(t *testing.T) {
	const raw = "super-secret-value"
	type config struct {
		key  secret.Secret
		keys []secret.Secret
		byID map[string]secret.Secret
	}
	s := secret.New(raw)
	c := config{key: s, keys: []secret.Secret{s}, byID: map[string]secret.Secret{"k": s}}

	for _, verb := range []string{"%v", "%+v", "%#v", "%s"} {
		for _, v := range []any{c, &c} {
			if out := fmt.Sprintf(verb, v); strings.Contains(out, raw) {
				t.Errorf("%T %s leaks: %s", v, verb, out)
			}
		}
	}
}

func TestSecret_ZeroValueIsEmpty(t *testing.T) {
	var s secret.Secret
	if got := s.Value(); got != "" {
		t.Errorf("zero Secret Value() = %q, want empty", got)
	}
}

func TestSecret_DeepEqualComparesValues(t *testing.T) {
	if !reflect.DeepEqual(secret.New("a"), secret.New("a")) {
		t.Error("DeepEqual of Secrets with the same value = false")
	}
	if reflect.DeepEqual(secret.New("a"), secret.New("b")) {
		t.Error("DeepEqual of Secrets with different values = true")
	}
}
