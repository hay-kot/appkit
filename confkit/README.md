# confkit

```go
import "github.com/hay-kot/appkit/confkit"
```

confkit fills one config struct from a chain of layers: struct defaults, code, config files, environment variables and command-line flags. Env names, flag names and file keys come from the field path, so you never keep a list of names by hand, and `-help` output comes from the same struct. Stdlib only: YAML and TOML work by passing your own `yaml.Unmarshal` or `toml.Unmarshal`.

Runnable versions of every snippet here are in [`example_test.go`](./example_test.go).

## Quick start

```go
type Postgres struct {
	Host     string        `default:"localhost" help:"database host"`
	Port     int           `default:"5432" help:"database port"`
	Password secret.Secret `help:"database password"` // redacted in help and errors
}

type Config struct {
	Postgres Postgres      // nested struct: adds the "postgres" segment
	Timeout  time.Duration `default:"30s" short:"t" help:"request timeout"`
	Origins  []string      `help:"CORS origins"`
	Debug    bool          `help:"verbose logging"`
}

func main() {
	cfg, err := confkit.Load[Config](
		confkit.WithDescription("example API server"),
		confkit.WithDefaults(),
		confkit.WithFile(
			confkit.Format(yaml.Unmarshal, ".yaml", ".yml"),
			confkit.PathFlag("config"), // -config and $APP_CONFIG_FILE
			confkit.Resolve(func() ([]string, error) { return []string{"./app.yaml"}, nil }),
		),
		confkit.WithEnv("APP", os.Environ()),
		confkit.WithArgs(os.Args[1:]),
	)
	if errors.Is(err, confkit.ErrHelp) {
		os.Exit(0) // Load already printed usage
	}
	if err != nil {
		log.Fatal(err) // every bad value from every layer, each naming its key and source
	}
	_ = cfg
}
```

The order of the options is the precedence: here flags beat env, env beats the file, and the file beats defaults. confkit has no built-in order.

## Names

Every field gets three names from its Go path. With prefix `APP`, the field `Postgres.SSLMode` gives:

| Source | Name |
| --- | --- |
| env | `APP_POSTGRES_SSL_MODE` |
| flag | `-postgres-ssl-mode` |
| file key | `ssl_mode` under `postgres` (written `postgres.ssl_mode` in errors and `Field.Key`) |

Words split on case changes and keep acronyms whole: `DBHost` is `db_host`, `HTTP2Port` is `http2_port`, `UserIDs` is `user_ids`. Embedded structs add no segment. Brand names such as `OAuth` or `GitHub` split into two words; give them a `conf` tag.

## Tags

| Tag | Effect |
| --- | --- |
| `conf:"name"` | renames this segment for env, flag and file key |
| `conf:"-"` | confkit ignores the field |
| `conf:",secret"` | redacts the value in help and errors (automatic for `secret.Secret`) |
| `default:"..."` | value for `WithDefaults`, parsed like an env value |
| `help:"..."` | text in `-help` output |
| `env:"NAME"` | full env name without the prefix; on a nested struct, renames that segment only |
| `env:"A,B,$C"` | several env names, the first one set wins; `$` means no prefix |
| `env:"-"` | no env binding |
| `flag:"name"` / `flag:"-"` | same rules as `env`, for flags |
| `short:"p"` | one-letter flag alias |
| `sep:";"` | separator for slices and maps in env, flags and defaults (default `,`) |

## Layers

```go
confkit.WithDefaults()                          // default:"..." tags
confkit.WithFunc(func(c *Config) { ... })       // code; sees what earlier layers set
confkit.WithFile(fileOptions...)                // config files, see below
confkit.WithEnv("APP", os.Environ())            // APP_* variables
confkit.WithArgs(os.Args[1:], confkit.Rest(&args)) // flags; Rest keeps positional args
confkit.WithMap("overrides", map[string]any{...})  // a tree keyed like a file
confkit.WithFieldFunc("vault", func(f confkit.Field) (string, bool) { ... })
```

`Load` reads env and args before it applies any layer, so `-config` and `$APP_CONFIG_FILE` pick the file wherever `WithFile` sits in the chain, and `-help` works even when the file is broken.

`WithFieldFunc` is the hook for secret stores and other per-value sources. It is called once per field with a [`Field`](https://pkg.go.dev/github.com/hay-kot/appkit/confkit#Field) (`Path`, `Key`, `Env`, `Flag`, `Help`, `Default`, `Secret`), and the returned string is parsed like an env value. The name argument only labels the layer in help and errors:

```go
confkit.WithFieldFunc("docker secrets", func(f confkit.Field) (string, bool) {
	b, err := os.ReadFile("/run/secrets/" + strings.ReplaceAll(f.Key, ".", "_"))
	if err != nil {
		return "", false
	}
	return strings.TrimSpace(string(b)), true
})
```

## Files

| Option | Effect |
| --- | --- |
| `Format(unmarshal, exts...)` | adds a format; `unmarshal` has the signature of `json.Unmarshal`. A path with an unknown extension uses the first format |
| `JSON` | the built-in JSON format, used when no `Format` is given |
| `PathFlag("config")` | the user picks the file with `-config` or `$APP_CONFIG_FILE` |
| `Resolve(fn)` | candidate paths in priority order; missing files are skipped. Used only when no explicit path is given |
| `Merge()` | load every existing candidate in order, later files win per value |
| `FileRequired()` | error when no file is found |
| `Strict()` | unknown keys are an error (default: ignored) |
| `KeyTag("yaml")` | file keys follow an existing struct tag, see below |

confkit unmarshals into a `map[string]any`, never into your struct. Only keys present in the file are set, so `debug: false` overrides an earlier `true`, and a missing key keeps the earlier value.

### Existing yaml or toml tags

Because the unmarshal function never sees the struct, `yaml` tags do nothing on their own. Use `KeyTag` so file keys follow them:

```go
type Config struct {
	Environment string    `yaml:"mode"`          // file key mode; env APP_ENVIRONMENT
	Telemetry   Telemetry `yaml:"opentelemetry"` // file section opentelemetry; flags -telemetry-*
	Logging     Logging   `yaml:",inline"`       // no file section; flags -logging-*
	Internal    string    `yaml:"-"`             // no file key; env and flags still work
	Owner       string    `conf:"owner_name" yaml:"owner"` // conf wins: file key owner_name
}

confkit.WithFile(confkit.Format(yaml.Unmarshal, ".yaml"), confkit.KeyTag("yaml"), confkit.Strict())
```

An empty tag name (`yaml:",omitempty"`) keeps the derived key. `,inline` on a field that is not a struct is an error. The rules also apply to structs in lists and maps. `KeyTag` changes only that file layer: env names, flags, `Field.Key` and `WithMap` keys still come from the field path and `conf` tags.

## Values

- Env vars, flags, defaults and `WithFieldFunc` values are strings. confkit parses them with `encoding.TextUnmarshaler` when the type has it, else `time.ParseDuration` or `strconv`. To support a custom type, implement `UnmarshalText`.
- Slices split on `sep`. Maps take `key:value` pairs. A repeated flag appends.
- An empty env var counts as unset.
- Slices and maps replace what earlier layers set; they do not merge.
- Slices and maps of structs can only come from files and `WithMap`.
- Pointer fields stay nil until a layer sets them. A pointer to a struct is allocated when a layer sets a field inside it.

## Errors and help

`Load` runs every layer and returns all value errors joined, each naming the key and source, with secrets redacted:

```
postgres.port: env APP_POSTGRES_PORT="abc": invalid syntax
timeout: flag -timeout="soon": time: invalid duration "soon"
```

Setup problems, such as two fields that derive the same env name or an unsupported field type, are also returned by `Load`. `-h` and `-help` print usage and return `ErrHelp`. `Loader.Usage(w)` prints the same text on demand:

```go
l := confkit.New[Config](opts...)
l.Usage(os.Stderr)
```

confkit does not validate values. Check the returned struct yourself.

## Gotchas

- A `default` tag needs `WithDefaults()` in the chain; without it, tags do nothing.
- Layer order is precedence. Put `WithDefaults()` first and `WithArgs` last unless you want something else.
- Only one `WithArgs` layer, and only one `WithFile` layer with a `PathFlag`.
- A positional argument is an error unless you pass `Rest(&dst)`.
- `WithMap` rejects unknown keys. `WithFile` ignores them unless `Strict()` is set.
- Unexported fields are skipped. Use `conf:"-"` to skip an exported field that confkit cannot parse, such as a func.

## API

```go
func Load[T any](opts ...Option) (T, error)
func New[T any](opts ...Option) *Loader[T]
func (l *Loader[T]) Load() (T, error)
func (l *Loader[T]) Usage(w io.Writer)
var ErrHelp error

type Option interface{ /* unexported */ }
func WithDefaults() Option
func WithFunc[T any](fn func(*T)) Option
func WithFile(opts ...FileOption) Option
func WithEnv(prefix string, environ []string) Option
func WithArgs(args []string, opts ...ArgsOption) Option
func WithMap(name string, m map[string]any) Option
func WithFieldFunc(name string, fn func(f Field) (value string, ok bool)) Option
func WithDescription(text string) Option

type ArgsOption struct{ /* unexported */ }
func Rest(dst *[]string) ArgsOption

type FileOption struct{ /* unexported */ }
var JSON FileOption
func Format(unmarshal func(data []byte, v any) error, exts ...string) FileOption
func PathFlag(name string) FileOption
func Resolve(fn func() ([]string, error)) FileOption
func Merge() FileOption
func FileRequired() FileOption
func Strict() FileOption
func KeyTag(name string) FileOption

type Field struct {
	Path    string   // "Postgres.Host"
	Key     string   // "postgres.host"
	Env     []string // env names without the prefix
	Flag    string   // "postgres-host"
	Help    string
	Default string
	Secret  bool
}
```
