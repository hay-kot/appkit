package stackerr

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
)

var _ slog.LogValuer = (*stacktrace)(nil)

type slogRecord struct {
	Error json.RawMessage `json:"error"`
}

func logError(t *testing.T, err error) json.RawMessage {
	t.Helper()

	var buf bytes.Buffer
	slog.New(slog.NewJSONHandler(&buf, nil)).Error("request error", slog.Any("error", err))

	var record slogRecord
	if jerr := json.Unmarshal(buf.Bytes(), &record); jerr != nil {
		t.Fatalf("decode %q: %v", buf.String(), jerr)
	}
	return record.Error
}

func TestLogValue(t *testing.T) {
	raw := logError(t, Wrap(errors.New("db down")))

	var group struct {
		Msg   string  `json:"msg"`
		Stack []frame `json:"stack"`
	}
	if err := json.Unmarshal(raw, &group); err != nil {
		t.Fatalf("decode group %s: %v", raw, err)
	}

	if group.Msg != "db down" {
		t.Errorf("msg: got %q", group.Msg)
	}
	if len(group.Stack) != 2 {
		t.Fatalf("stack: got %+v, want the trace frame and the cause", group.Stack)
	}
	top := group.Stack[0]
	if !strings.HasSuffix(top.Source, "slog_test.go") || !strings.Contains(top.Function, "TestLogValue") || top.Line == 0 {
		t.Errorf("top frame: got %+v, want this test's call site", top)
	}
	if group.Stack[1].Error != "db down" {
		t.Errorf("cause frame: got %+v", group.Stack[1])
	}
}

func TestLogValueJoinedCauses(t *testing.T) {
	raw := logError(t, Wrap(errors.Join(errors.New("a"), New("b"))))

	var group struct {
		Stack []frame `json:"stack"`
	}
	if err := json.Unmarshal(raw, &group); err != nil {
		t.Fatalf("decode group %s: %v", raw, err)
	}

	var got []string
	for _, f := range group.Stack {
		got = append(got, f.Error)
	}
	want := []string{"a\nb", "a\nb", "a", "b"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("stack errors: got %q, want %q", got, want)
	}
}

func TestLogValueWrappedByPlainError(t *testing.T) {
	raw := logError(t, fmt.Errorf("handler: %w", Wrap(errors.New("db down"))))

	var text string
	if err := json.Unmarshal(raw, &text); err != nil {
		t.Fatalf("want a plain string, got %s: %v", raw, err)
	}
	if text != "handler: db down" {
		t.Errorf("got %q", text)
	}
}
