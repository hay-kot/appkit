# secret

```go
import "github.com/hay-kot/appkit/secret"
```

secret provides `Secret`, a type that holds a secret string, never prints it, and resolves it from an environment variable, a file or a source you register when the config is unmarshaled. Stdlib only.

Runnable versions of the snippets here are in [`example_test.go`](./example_test.go).

## Quick start

```go
type Config struct {
	DatabaseURL secret.Secret `json:"database_url"`
	APIKey      secret.Secret `json:"api_key"`
}

// config.json:
// { "database_url": "env:DATABASE_URL", "api_key": "file:/run/secrets/api_key" }

var cfg Config
if err := json.Unmarshal(data, &cfg); err != nil {
	log.Fatal(err) // unset env var or unreadable file: fails at load time
}

db, err := sql.Open("pgx", cfg.DatabaseURL.Value()) // the only way to read it
fmt.Println(cfg.APIKey)                              // [redacted]
```

Build one in code with `secret.New("value")`. The zero `Secret` is valid and `Value()` returns `""`.

## Resolution

`UnmarshalText` and `UnmarshalJSON` split the input at the first `:`. If the part before it is a registered prefix, the matching resolver gets the rest.

| Input | Result |
| --- | --- |
| `env:NAME` | The value of `NAME`. An empty but set variable gives `""`. |
| `file:/path` | The file contents with trailing `\r` and `\n` removed. |
| `postgres://user:pw@host/db` | Used as is: `postgres` is not a registered prefix. |
| `plain` | Used as is. |
| `:value` | Used as is: the prefix is empty. |
| `name:value` | Used as is unless `name` is registered. |

Errors:

| Cause | Message |
| --- | --- |
| `env:NAME`, `NAME` unset | `secret env var "NAME" is not set` |
| `file:/path`, read fails | `secret file "/path": <os error>` (wraps it, so `errors.Is(err, fs.ErrNotExist)` works) |
| JSON value is not a string | `secret: expected JSON string: ...` |

The messages never contain a secret value.

`secret.New` does no resolution: `secret.New("env:NAME").Value()` is `"env:NAME"`.

## Custom sources

```go
func init() {
	secret.Register("vault", func(path string) (string, error) {
		return vaultClient.Read(path) // for "vault:kv/data/app", path is "kv/data/app"
	})
}
```

Call `Register` from `init()` or before any secret is unmarshaled. It is not safe to call concurrently with unmarshaling. It panics on an empty prefix, a prefix with `:`, a nil resolver, or a prefix that is already registered (`env` and `file` included).

## Redaction

| What | Output |
| --- | --- |
| `fmt` with `%s`, `%v`, `%+v`, `%q`, `%#v`, `%d`, `%x` | `[redacted]` (`%q` gives `"[redacted]"`) |
| `String()`, `GoString()` | `[redacted]` |
| `MarshalText`, `MarshalJSON` | `[redacted]` (`"[redacted]"` in JSON) |
| a `Secret` in an unexported struct field printed with `%v` or `%+v` | no value (`Secret` holds a pointer, so fmt prints an address) |

Marshaling does not round-trip. Writing a config out and reading it back gives the literal string `[redacted]`.

## Use with confkit

`confkit` treats a `secret.Secret` field as a secret: its value is hidden in `-help` output and in errors. confkit parses the field through `UnmarshalText`, so `env:NAME` and `file:/path` work in a config file, an env variable or a flag. A bad reference fails in `confkit.Load` with the key and source named and the value hidden.

```go
type Postgres struct {
	Password secret.Secret `help:"database password"`
}
```

```
APP_POSTGRES_PASSWORD=file:/run/secrets/pg_password
```

## Gotchas

- `Secret` is a struct, not a string type. Use `s.Value()` to read it. `secret.Secret("x")` and `string(s)` do not compile.
- `==` does not compile. Compare `a.Value() == b.Value()`. `reflect.DeepEqual` compares the values.
- A `Secret` cannot be a map key.
- A loader that sets fields by reflection on their kind, without `encoding.TextUnmarshaler`, cannot fill a `Secret`. Use a loader that supports `UnmarshalText` or `UnmarshalJSON`, such as `encoding/json` or `confkit`.
- `Value()` returns the plain string. Passing it to `log` or `fmt` leaks it, so only hand it to the client that needs it.
- Resolution happens only on unmarshal. `New` and struct literals are not resolved.
- Prefix names are case sensitive, and a typo such as `ENV:NAME` is read as a literal.

## API

```go
type Secret struct{ /* unexported */ }

func New(value string) Secret
func (s Secret) Value() string
func (s Secret) String() string
func (s Secret) GoString() string
func (s Secret) Format(f fmt.State, verb rune)
func (s Secret) MarshalText() ([]byte, error)
func (s *Secret) UnmarshalText(b []byte) error
func (s Secret) MarshalJSON() ([]byte, error)
func (s *Secret) UnmarshalJSON(b []byte) error

type Resolver func(value string) (string, error)
func Register(prefix string, fn Resolver)
```
