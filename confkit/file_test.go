package confkit_test

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hay-kot/appkit/confkit"
)

// kvUnmarshal reads "section.key=value" lines into nested map[any]any, the
// shape yaml.v2 produces, to test a non-JSON Format and normalization.
func kvUnmarshal(data []byte, v any) error {
	root := map[any]any{}
	for line := range strings.Lines(string(data)) {
		k, val, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok {
			return fmt.Errorf("bad line %q", line)
		}
		parts := strings.Split(k, ".")
		m := root
		for _, p := range parts[:len(parts)-1] {
			next, ok := m[p].(map[any]any)
			if !ok {
				next = map[any]any{}
				m[p] = next
			}
			m = next
		}
		m[parts[len(parts)-1]] = val
	}
	out, ok := v.(*map[string]any)
	if !ok {
		return fmt.Errorf("unexpected target %T", v)
	}
	*out = map[string]any{}
	for k, val := range root {
		(*out)[fmt.Sprint(k)] = val
	}
	return nil
}

var kv = confkit.Format(kvUnmarshal, ".kv")

func TestFormatByExtension(t *testing.T) {
	kvFile := writeFile(t, "c.kv", "db.host=kv-host\ndb.port=7\n")
	jsonFile := writeFile(t, "c.json", `{"db": {"host": "json-host"}}`)
	noExt := writeFile(t, "config", `{"db": {"host": "first-format"}}`)

	cfg := mustLoad(t, confkit.WithFile(confkit.JSON, kv, files(kvFile)))
	if cfg.DB.Host != "kv-host" || cfg.DB.Port != 7 {
		t.Errorf("kv: got %+v", cfg.DB)
	}
	cfg = mustLoad(t, confkit.WithFile(confkit.JSON, kv, files(jsonFile)))
	if cfg.DB.Host != "json-host" {
		t.Errorf("json: got %+v", cfg.DB)
	}
	cfg = mustLoad(t, confkit.WithFile(confkit.JSON, kv, files(noExt)))
	if cfg.DB.Host != "first-format" {
		t.Errorf("unknown extension should use the first format, got %+v", cfg.DB)
	}
}

func TestPathFlag(t *testing.T) {
	fromFlag := writeFile(t, "flag.json", `{"name": "flag"}`)
	fromEnv := writeFile(t, "env.json", `{"name": "env"}`)
	resolved := writeFile(t, "resolved.json", `{"name": "resolved"}`)
	opts := func(args, env []string) []confkit.Option {
		return []confkit.Option{
			// WithArgs comes after WithFile on purpose: -config must work in either position.
			confkit.WithFile(confkit.PathFlag("config"), files(resolved)),
			confkit.WithEnv("APP", env),
			confkit.WithArgs(args),
		}
	}

	tests := []struct {
		args, env []string
		want      string
	}{
		{nil, nil, "resolved"},
		{nil, []string{"APP_CONFIG_FILE=" + fromEnv}, "env"},
		{[]string{configFlag, fromFlag}, []string{"APP_CONFIG_FILE=" + fromEnv}, "flag"},
	}
	for _, tt := range tests {
		cfg := mustLoad(t, opts(tt.args, tt.env)...)
		if cfg.Name != tt.want {
			t.Errorf("args=%q env=%q: got %q, want %q", tt.args, tt.env, cfg.Name, tt.want)
		}
	}

	missing := filepath.Join(t.TempDir(), "missing.json")
	if _, err := load(t, opts([]string{configFlag, missing}, nil)...); err == nil {
		t.Error("a missing explicit path should be an error")
	}
	if _, err := load(t, opts([]string{configFlag, fromFlag, configFlag, fromEnv}, nil)...); err == nil {
		t.Error("two explicit paths without Merge should be an error")
	}
}

func TestResolveSkipsMissingAndMerge(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing.json")
	system := writeFile(t, "system.json", `{"name": "system", "db": {"host": "system-host", "port": 1}}`)
	user := writeFile(t, "user.json", `{"db": {"port": 2}}`)

	cfg := mustLoad(t, confkit.WithFile(files(missing, system, user)))
	if cfg.Name != "system" || cfg.DB.Port != 1 {
		t.Errorf("first existing candidate only: got %+v", cfg)
	}

	cfg = mustLoad(t, confkit.WithFile(files(missing, system, user), confkit.Merge()))
	if cfg.Name != "system" || cfg.DB.Host != "system-host" || cfg.DB.Port != 2 {
		t.Errorf("merge: later files should win per value, got %+v", cfg)
	}

	cfg = mustLoad(t,
		confkit.WithFile(confkit.PathFlag("config"), confkit.Merge()),
		confkit.WithArgs([]string{configFlag, system, configFlag, user}),
	)
	if cfg.DB.Host != "system-host" || cfg.DB.Port != 2 {
		t.Errorf("repeated -config with Merge: got %+v", cfg.DB)
	}
}

func TestFileRequiredStrictAndEmpty(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing.json")
	if _, err := load(t, confkit.WithFile(files(missing), confkit.FileRequired())); err == nil {
		t.Error("FileRequired with no file should be an error")
	}

	typo := writeFile(t, "c.json", `{"db": {"hots": "x"}, "other_tool": 1}`)
	if _, err := load(t, confkit.WithFile(files(typo))); err != nil {
		t.Errorf("unknown keys should be ignored by default, got %v", err)
	}
	_, err := load(t, confkit.WithFile(files(typo), confkit.Strict()))
	if err == nil || !strings.Contains(err.Error(), "db.hots: file "+typo+": unknown key") {
		t.Errorf("Strict should name the key and file, got %v", err)
	}

	empty := writeFile(t, "empty.json", "  \n")
	if _, err := load(t, confkit.WithFile(files(empty))); err != nil {
		t.Errorf("an empty file should load as no values, got %v", err)
	}

	bad := writeFile(t, "bad.json", `{"db": "not a table", "name": ["x"]}`)
	_, err = load(t, confkit.WithFile(files(bad)))
	if err == nil || !strings.Contains(err.Error(), "db: file "+bad+": expected a table") || !strings.Contains(err.Error(), "name: file") {
		t.Errorf("shape errors should be collected, got %v", err)
	}
}

func TestResolveError(t *testing.T) {
	_, err := load(t, confkit.WithFile(confkit.Resolve(func() ([]string, error) {
		return nil, fmt.Errorf("no home dir")
	})))
	if err == nil || !strings.Contains(err.Error(), "no home dir") {
		t.Errorf("got %v", err)
	}
}
