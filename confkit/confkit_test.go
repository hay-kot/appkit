package confkit_test

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/hay-kot/appkit/confkit"
	"github.com/hay-kot/appkit/secret"
)

type DB struct {
	Host     string        `default:"localhost" help:"database host"`
	Port     int           `default:"5432"`
	Password secret.Secret `default:"hunter2"`
	SSLMode  string        `default:"disable"`
}

type Server struct {
	Enabled bool
	Origins []string          `default:"*"`
	Labels  map[string]string `default:"team:core"`
	Timeout time.Duration     `default:"5s"`
	Retries *int
}

type Upstream struct {
	Name string
	Port int
}

type Config struct {
	Name      string `default:"app"`
	DB        DB
	Server    *Server
	Upstreams []Upstream
	Ignored   func() `conf:"-"`
}

const configFlag = "-config"

func load(t *testing.T, opts ...confkit.Option) (Config, error) {
	t.Helper()
	opts = append([]confkit.Option{confkit.WithTestOutput(io.Discard, "app")}, opts...)
	return confkit.Load[Config](opts...)
}

func mustLoad(t *testing.T, opts ...confkit.Option) Config {
	t.Helper()
	cfg, err := load(t, opts...)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	return cfg
}

func writeFile(t *testing.T, name, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func files(paths ...string) confkit.FileOption {
	return confkit.Resolve(func() ([]string, error) { return paths, nil })
}

func TestDerivedNames(t *testing.T) {
	cfg := mustLoad(t,
		confkit.WithEnv("APP", []string{"APP_DB_SSL_MODE=require", "APP_SERVER_ENABLED=true"}),
		confkit.WithArgs([]string{"-db-host", "db.internal", "-server-timeout=1m"}),
	)
	if cfg.DB.SSLMode != "require" || !cfg.Server.Enabled {
		t.Errorf("env names: got %+v %+v", cfg.DB, cfg.Server)
	}
	if cfg.DB.Host != "db.internal" || cfg.Server.Timeout != time.Minute {
		t.Errorf("flag names: got %+v %+v", cfg.DB, cfg.Server)
	}
}

func TestPluralAcronymNames(t *testing.T) {
	type Plurals struct {
		UserIDs      []int
		RedirectURIs []string
		PRs          bool
	}
	p := writeFile(t, "c.json", `{"redirect_uris": ["https://a", "https://b"]}`)
	cfg, err := confkit.Load[Plurals](
		confkit.WithTestOutput(io.Discard, "app"),
		confkit.WithFile(files(p)),
		confkit.WithEnv("APP", []string{"APP_USER_IDS=1,2"}),
		confkit.WithArgs([]string{"-prs"}),
	)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(cfg.UserIDs, []int{1, 2}) || len(cfg.RedirectURIs) != 2 || !cfg.PRs {
		t.Errorf("got %+v", cfg)
	}
}

// TestPrecedence covers the merge table: later layers win per leaf, false,
// 0 and "" count as set, and the chain order alone decides precedence.
func TestPrecedence(t *testing.T) {
	file := writeFile(t, "c.json", `{"db": {"host": "from-file", "port": 0}, "server": {"enabled": false}}`)
	env := []string{"APP_DB_HOST=from-env", "APP_SERVER_ENABLED=true", "APP_NAME="}

	fileThenEnv := mustLoad(t,
		confkit.WithDefaults(),
		confkit.WithFile(files(file)),
		confkit.WithEnv("APP", env),
	)
	if fileThenEnv.DB.Host != "from-env" || !fileThenEnv.Server.Enabled {
		t.Errorf("file -> env: env should win, got %+v %+v", fileThenEnv.DB, fileThenEnv.Server)
	}
	if fileThenEnv.DB.Port != 0 {
		t.Errorf("file port 0 should replace the default, got %d", fileThenEnv.DB.Port)
	}
	if fileThenEnv.Name != "app" {
		t.Errorf("empty env var should count as unset, got %q", fileThenEnv.Name)
	}

	envThenFile := mustLoad(t,
		confkit.WithDefaults(),
		confkit.WithEnv("APP", env),
		confkit.WithFile(files(file)),
	)
	if envThenFile.DB.Host != "from-file" || envThenFile.Server.Enabled {
		t.Errorf("env -> file: file should win, got %+v %+v", envThenFile.DB, envThenFile.Server)
	}

	withFlags := mustLoad(t,
		confkit.WithDefaults(),
		confkit.WithEnv("APP", env),
		confkit.WithArgs([]string{"-db-host=", "-server-enabled=false"}),
	)
	if withFlags.DB.Host != "" || withFlags.Server.Enabled {
		t.Errorf("flags set to empty and false should win, got %+v %+v", withFlags.DB, withFlags.Server)
	}
}

func TestWithFuncSeesEarlierLayers(t *testing.T) {
	var seen string
	cfg := mustLoad(t,
		confkit.WithDefaults(),
		confkit.WithFunc(func(c *Config) {
			seen = c.DB.Host
			c.DB.Port = 6000
		}),
		confkit.WithEnv("APP", []string{"APP_DB_HOST=later"}),
	)
	if seen != "localhost" || cfg.DB.Port != 6000 || cfg.DB.Host != "later" {
		t.Errorf("seen %q, got %+v", seen, cfg.DB)
	}
}

func TestWithFuncTypeMismatch(t *testing.T) {
	_, err := load(t, confkit.WithFunc(func(*DB) {}))
	if err == nil || !strings.Contains(err.Error(), "WithFunc") {
		t.Fatalf("want a WithFunc type error, got %v", err)
	}
}

func TestListsReplaceAcrossLayers(t *testing.T) {
	file := writeFile(t, "c.json", `{"server": {"origins": ["a", "b", "c"], "labels": {"x": "1"}}}`)
	cfg := mustLoad(t, confkit.WithDefaults(), confkit.WithFile(files(file)))
	if !slices.Equal(cfg.Server.Origins, []string{"a", "b", "c"}) {
		t.Errorf("file slice should replace the default, got %q", cfg.Server.Origins)
	}
	if !reflect.DeepEqual(cfg.Server.Labels, map[string]string{"x": "1"}) {
		t.Errorf("file map should replace the default whole, got %v", cfg.Server.Labels)
	}

	cfg = mustLoad(t,
		confkit.WithDefaults(),
		confkit.WithFile(files(file)),
		confkit.WithArgs([]string{"-server-origins", "d,e", "-server-origins", "f", "-server-labels", "y:2"}),
	)
	if !slices.Equal(cfg.Server.Origins, []string{"d", "e", "f"}) {
		t.Errorf("repeated flags should append to each other and replace the file, got %q", cfg.Server.Origins)
	}
	if !reflect.DeepEqual(cfg.Server.Labels, map[string]string{"y": "2"}) {
		t.Errorf("flag map should replace the file map, got %v", cfg.Server.Labels)
	}
}

func TestPointersAndNull(t *testing.T) {
	cfg := mustLoad(t, confkit.WithArgs([]string{"-server-retries", "3"}))
	if cfg.Server == nil || cfg.Server.Retries == nil || *cfg.Server.Retries != 3 {
		t.Fatalf("pointer leaf and pointer section should be allocated, got %+v", cfg.Server)
	}

	file := writeFile(t, "c.json", `{"server": {"retries": null}, "name": null}`)
	cfg = mustLoad(t, confkit.WithDefaults(), confkit.WithArgs([]string{"-server-retries", "3"}), confkit.WithFile(files(file)))
	if cfg.Server.Retries != nil || cfg.Name != "" {
		t.Errorf("null should reset to the zero value, got retries=%v name=%q", cfg.Server.Retries, cfg.Name)
	}
}

func TestFileOnlySliceOfStructs(t *testing.T) {
	file := writeFile(t, "c.json", `{"upstreams": [{"name": "a", "port": 1}, {"name": "b", "port": "2"}]}`)
	cfg := mustLoad(t, confkit.WithFile(files(file)))
	want := []Upstream{{"a", 1}, {"b", 2}}
	if !reflect.DeepEqual(cfg.Upstreams, want) {
		t.Errorf("got %+v, want %+v", cfg.Upstreams, want)
	}
}

func TestMultipleEnvNames(t *testing.T) {
	type C struct {
		Endpoint string `env:"ENDPOINT,OLD_ENDPOINT,$STANDARD_ENDPOINT"`
	}
	tests := []struct {
		env  []string
		want string
	}{
		{[]string{"STANDARD_ENDPOINT=std"}, "std"},
		{[]string{"STANDARD_ENDPOINT=std", "APP_OLD_ENDPOINT=old"}, "old"},
		{[]string{"STANDARD_ENDPOINT=std", "APP_OLD_ENDPOINT=old", "APP_ENDPOINT=new"}, "new"},
		{[]string{"APP_ENDPOINT=", "APP_OLD_ENDPOINT=old"}, "old"},
	}
	for _, tt := range tests {
		cfg, err := confkit.Load[C](confkit.WithEnv("APP", tt.env))
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Endpoint != tt.want {
			t.Errorf("env %q: got %q, want %q", tt.env, cfg.Endpoint, tt.want)
		}
	}
}

func TestTwoEnvPrefixes(t *testing.T) {
	cfg := mustLoad(t,
		confkit.WithEnv("OLD", []string{"OLD_DB_HOST=old", "OLD_DB_PORT=1"}),
		confkit.WithEnv("APP", []string{"APP_DB_HOST=new"}),
	)
	if cfg.DB.Host != "new" || cfg.DB.Port != 1 {
		t.Errorf("got %+v", cfg.DB)
	}
}

func TestErrorsNameSourceAndRedactSecrets(t *testing.T) {
	type C struct {
		Port  int
		Token secret.Secret `env:"TOKEN"`
		Key   int           `conf:",secret"`
	}
	_, err := confkit.Load[C](
		confkit.WithEnv("APP", []string{"APP_PORT=abc", "APP_KEY=sekrit"}),
		confkit.WithArgs([]string{"-token", "env:CONFKIT_NOT_SET_XYZ"}),
	)
	if err == nil {
		t.Fatal("want errors")
	}
	msg := err.Error()
	for _, want := range []string{
		`port: env APP_PORT="abc": invalid syntax`,
		`key: env APP_KEY=[redacted]: invalid syntax`,
		`token: flag -token=[redacted]: secret env var "CONFKIT_NOT_SET_XYZ" is not set`,
	} {
		if !strings.Contains(msg, want) {
			t.Errorf("error should contain %q, got:\n%s", want, msg)
		}
	}
	if strings.Contains(msg, "sekrit") {
		t.Errorf("error leaks a secret value:\n%s", msg)
	}
}

func TestArgs(t *testing.T) {
	var rest []string
	cfg := mustLoad(t, confkit.WithArgs([]string{"-server-enabled", "-name", "x", "a", "b"}, confkit.Rest(&rest)))
	if !cfg.Server.Enabled || cfg.Name != "x" || !slices.Equal(rest, []string{"a", "b"}) {
		t.Errorf("got %+v rest=%q", cfg, rest)
	}

	if _, err := load(t, confkit.WithArgs([]string{"pos"})); err == nil || !strings.Contains(err.Error(), `unexpected argument "pos"`) {
		t.Errorf("positional without Rest: got %v", err)
	}
	if _, err := load(t, confkit.WithArgs([]string{"-nope"})); err == nil || !strings.Contains(err.Error(), "-nope") {
		t.Errorf("unknown flag: got %v", err)
	}
	if _, err := load(t, confkit.WithArgs([]string{"-upstreams", "x"})); err == nil {
		t.Error("a file-only field should have no flag")
	}
}

func TestHelp(t *testing.T) {
	var out bytes.Buffer
	broken := writeFile(t, "c.json", `{not json`)
	_, err := confkit.Load[Config](
		confkit.WithTestOutput(&out, "app"),
		confkit.WithFile(confkit.PathFlag("config")),
		confkit.WithArgs([]string{configFlag, broken, "-h"}),
	)
	if !errors.Is(err, confkit.ErrHelp) {
		t.Fatalf("want ErrHelp, got %v", err)
	}
	if !strings.Contains(out.String(), "-db-host string") {
		t.Errorf("help was not printed:\n%s", out.String())
	}
}

func TestWithMapAndFieldFunc(t *testing.T) {
	cfg := mustLoad(t,
		confkit.WithMap("fixture", map[string]any{"db": map[string]any{"port": 1}}),
		confkit.WithFieldFunc("vault", func(f confkit.Field) (string, bool) {
			return "from-vault", f.Key == "db.host"
		}),
	)
	if cfg.DB.Port != 1 || cfg.DB.Host != "from-vault" {
		t.Errorf("got %+v", cfg.DB)
	}
	_, err := load(t, confkit.WithMap("fixture", map[string]any{"db": map[string]any{"prot": 1}}))
	if err == nil || !strings.Contains(err.Error(), `db.prot: map fixture: unknown key`) {
		t.Errorf("WithMap should reject unknown keys, got %v", err)
	}
}

func TestNewErrors(t *testing.T) {
	type Dup struct {
		A string `env:"X"`
		B string `env:"X"`
	}
	if _, err := confkit.Load[Dup](); err == nil || !strings.Contains(err.Error(), `env name "X"`) {
		t.Errorf("env collision: got %v", err)
	}
	type Bad struct{ F func() }
	if _, err := confkit.Load[Bad](); err == nil || !strings.Contains(err.Error(), "unsupported type") {
		t.Errorf("unsupported type: got %v", err)
	}
	if _, err := confkit.Load[int](); err == nil || !strings.Contains(err.Error(), "must be a struct") {
		t.Errorf("non-struct: got %v", err)
	}
	if _, err := load(t, confkit.WithArgs(nil), confkit.WithArgs(nil)); err == nil {
		t.Error("two WithArgs layers should be an error")
	}
}
