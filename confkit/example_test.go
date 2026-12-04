package confkit_test

import (
	"fmt"
	"os"
	"time"

	"github.com/hay-kot/appkit/confkit"
	"github.com/hay-kot/appkit/secret"
)

func Example() {
	type Postgres struct {
		Host string `default:"localhost" help:"database host"`
		Port int    `default:"5432"`
	}
	type AppConfig struct {
		Postgres Postgres
		Timeout  time.Duration `default:"5s"`
		Origins  []string
	}

	cfg, err := confkit.Load[AppConfig](
		confkit.WithDefaults(),
		confkit.WithEnv("APP", []string{"APP_POSTGRES_HOST=db.internal", "APP_ORIGINS=a.com,b.com"}),
		confkit.WithArgs([]string{"-postgres-port", "6432", "-timeout", "1m"}),
	)
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println(cfg.Postgres.Host, cfg.Postgres.Port, cfg.Timeout, cfg.Origins)
	// Output: db.internal 6432 1m0s [a.com b.com]
}

func ExampleKeyTag() {
	type Telemetry struct {
		Endpoint string `json:"endpoint"`
	}
	type Config struct {
		Environment   string    `json:"mode"`
		OpenTelemetry Telemetry `json:"opentelemetry"`
	}

	f, err := os.CreateTemp("", "confkit-*.json")
	if err != nil {
		fmt.Println(err)
		return
	}
	defer func() { _ = os.Remove(f.Name()) }()
	if _, err := f.WriteString(`{"mode":"prod","opentelemetry":{"endpoint":"otel:4317"}}`); err != nil {
		fmt.Println(err)
		return
	}
	if err := f.Close(); err != nil {
		fmt.Println(err)
		return
	}

	// Without KeyTag the file keys would be "environment" and "open_telemetry".
	cfg, err := confkit.Load[Config](
		confkit.WithFile(
			confkit.KeyTag("json"),
			confkit.Resolve(func() ([]string, error) { return []string{f.Name()}, nil }),
		),
	)
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println(cfg.Environment, cfg.OpenTelemetry.Endpoint)
	// Output: prod otel:4317
}

func ExamplePathFlag() {
	type Config struct {
		Host string `default:"localhost"`
		Port int    `default:"8080"`
	}

	f, err := os.CreateTemp("", "confkit-*.json")
	if err != nil {
		fmt.Println(err)
		return
	}
	defer func() { _ = os.Remove(f.Name()) }()
	if _, err := f.WriteString(`{"host":"from-file","port":9000}`); err != nil {
		fmt.Println(err)
		return
	}
	if err := f.Close(); err != nil {
		fmt.Println(err)
		return
	}

	// -config picks the file. APP_PORT then overrides the file, and -host overrides both.
	cfg, err := confkit.Load[Config](
		confkit.WithDefaults(),
		confkit.WithFile(confkit.PathFlag("config")),
		confkit.WithEnv("APP", []string{"APP_PORT=9001"}),
		confkit.WithArgs([]string{"-config", f.Name(), "-host", "from-flag"}),
	)
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println(cfg.Host, cfg.Port)
	// Output: from-flag 9001
}

func ExampleWithFieldFunc() {
	type Postgres struct {
		Host     string `default:"db.internal"`
		Password secret.Secret
	}
	type Config struct {
		Postgres Postgres
	}

	// Stands in for a real secret store.
	store := map[string]string{"postgres.password": "hunter2-long"}

	cfg, err := confkit.Load[Config](
		confkit.WithDefaults(),
		confkit.WithFieldFunc("vault", func(f confkit.Field) (string, bool) {
			v, ok := store[f.Key]
			return v, ok
		}),
	)
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println(cfg.Postgres.Host, len(cfg.Postgres.Password.Value()))
	// Output: db.internal 12
}

func ExampleWithFunc() {
	type Config struct {
		Profile  string `default:"prod"`
		LogLevel string
		Retries  int
	}

	cfg, err := confkit.Load[Config](
		confkit.WithDefaults(),
		// Runs after defaults, so it can read values the defaults set.
		confkit.WithFunc(func(c *Config) {
			if c.Profile == "prod" {
				c.LogLevel = "warn"
				c.Retries = 5
			}
		}),
		confkit.WithEnv("APP", []string{"APP_LOG_LEVEL=error"}),
	)
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println(cfg.Profile, cfg.LogLevel, cfg.Retries)
	// Output: prod error 5
}

func ExampleWithMap() {
	type Server struct {
		Port  int
		Hosts []string
	}
	type Config struct {
		Name   string
		Server Server
	}

	// Keys match the file layout: server.port, server.hosts, name.
	values := map[string]any{
		"name": "billing",
		"server": map[string]any{
			"port":  8443,
			"hosts": []any{"a.internal", "b.internal"},
		},
	}

	cfg, err := confkit.Load[Config](
		confkit.WithMap("code", values),
	)
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println(cfg.Name, cfg.Server.Port, cfg.Server.Hosts)
	// Output: billing 8443 [a.internal b.internal]
}

func ExampleRest() {
	type Config struct {
		Verbose bool
	}

	var rest []string
	cfg, err := confkit.Load[Config](
		confkit.WithArgs(
			[]string{"-verbose", "build", "./cmd/app"},
			confkit.Rest(&rest),
		),
	)
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println(cfg.Verbose, rest)
	// Output: true [build ./cmd/app]
}

func Example_errors() {
	type Config struct {
		Port    int           `default:"8080"`
		Timeout time.Duration `default:"5s"`
		Token   secret.Secret
	}

	// secret.Secret resolves "env:NAME" references, and this variable is unset.
	// The error still redacts the value.
	_, err := confkit.Load[Config](
		confkit.WithDefaults(),
		confkit.WithEnv("APP", []string{"APP_PORT=eighty", "APP_TOKEN=env:CONFKIT_EXAMPLE_UNSET"}),
		confkit.WithArgs([]string{"-timeout", "soon"}),
	)
	fmt.Println(err)
	// Output:
	// port: env APP_PORT="eighty": invalid syntax
	// token: env APP_TOKEN=[redacted]: secret env var "CONFKIT_EXAMPLE_UNSET" is not set
	// timeout: flag -timeout="soon": time: invalid duration "soon"
}

func Example_tags() {
	type Config struct {
		Name     string   `conf:"service"`
		Port     int      `env:"HTTP_PORT,$PORT" flag:"listen"`
		Origins  []string `sep:";"`
		Verbose  bool     `short:"v"`
		Internal string   `conf:"-"`
	}

	// APP_HTTP_PORT is unset, so the unprefixed PORT is used.

	cfg, err := confkit.Load[Config](
		confkit.WithEnv("APP", []string{
			"APP_SERVICE=billing",
			"PORT=9090",
			"APP_ORIGINS=a.com;b.com",
			"APP_INTERNAL=ignored",
		}),
		confkit.WithArgs([]string{"-v"}),
	)
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Printf("%s %d %v %t %q\n", cfg.Name, cfg.Port, cfg.Origins, cfg.Verbose, cfg.Internal)
	// Output: billing 9090 [a.com b.com] true ""
}
