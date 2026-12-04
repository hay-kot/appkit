// Package confkit fills a config struct from a chain of layers: struct
// defaults, code, config files, environment variables and command-line
// flags. Env names, flag names and file keys derive from the field path, so
// a struct needs no list of names, and help output comes from the same
// struct.
//
// Layers run in the order they are passed, and a later layer wins for every
// value it sets. confkit picks no default order:
//
//	cfg, err := confkit.Load[Config](
//		confkit.WithDefaults(),
//		confkit.WithFile(confkit.JSON, confkit.PathFlag("config")),
//		confkit.WithEnv("APP", os.Environ()),
//		confkit.WithArgs(os.Args[1:]),
//	)
//
// # Names
//
// The field path Postgres.SSLMode gives the env name APP_POSTGRES_SSL_MODE,
// the flag -postgres-ssl-mode and the file key ssl_mode under postgres.
// Words split on case changes and keep acronyms whole. Embedded structs add
// no segment.
//
// # Tags
//
//	conf:"name"         override this segment's name for all three; conf:"-" skips the field
//	conf:",secret"      redact the value in help and errors (implied for secret.Secret)
//	default:"..."       value for WithDefaults, parsed like an env value
//	help:"..."          description in help output
//	env:"NAME"          full env name without the prefix; on a section, that segment only
//	env:"A,B,$C"        several env names, first set wins; $ means no prefix
//	env:"-"             no env binding
//	flag:"name"         same rules as env, for flags; flag:"-" for none
//	short:"p"           one-letter alias
//	sep:";"             separator for slices and maps (default ",")
//
// # Values
//
// Env vars, flags and defaults are strings. A string is parsed with
// encoding.TextUnmarshaler when the type has it, else time.ParseDuration or
// strconv. Slices split on sep, maps take key:value pairs, and a repeated
// flag appends. An empty env var counts as unset. Slices and maps replace
// what earlier layers set. Slices and maps of structs can only come from
// files and [WithMap].
//
// # Files
//
// [Format] takes any function with the signature of json.Unmarshal, so
// callers pass yaml.Unmarshal or toml.Unmarshal from their own imports.
// confkit decodes into map[string]any, so only keys present in the file are
// set. [Resolve] lists candidate files, [Merge] loads all of them in order,
// and [Strict] turns unknown keys into errors.
//
// Format functions never see the struct, so yaml or toml struct tags do not
// apply by themselves. [KeyTag] makes a file layer take its keys from such a
// tag: with KeyTag("yaml"), a field tagged yaml:"mode" reads the key mode,
// yaml:"-" has no file key and yaml:",inline" adds no segment. A conf name
// wins over the key tag, and env and flag names do not change:
//
//	confkit.WithFile(confkit.Format(yaml.Unmarshal, ".yaml"), confkit.KeyTag("yaml"))
//
// # Validation
//
// confkit reports values that do not parse, unknown flags and missing
// explicit files, each naming the key and its source. It does not validate
// values; check the returned struct yourself.
package confkit
