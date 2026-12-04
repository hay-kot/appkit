package secret_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/hay-kot/appkit/secret"
)

func ExampleNew() {
	s := secret.New("hunter2")
	fmt.Println(s.Value())
	fmt.Println(s)
	fmt.Printf("%v %+v %#v %q %d\n", s, s, s, s, s)
	fmt.Println(secret.Secret{}.Value() == "")
	// Output:
	// hunter2
	// [redacted]
	// [redacted] [redacted] [redacted] "[redacted]" [redacted]
	// true
}

func Example_unexportedField() {
	type conn struct {
		host string
		pass secret.Secret
	}
	fmt.Printf("%v\n", conn{host: "db", pass: secret.New("hunter2")}.host)
	fmt.Println(strings.Contains(fmt.Sprintf("%+v", conn{pass: secret.New("hunter2")}), "hunter2"))
	// Output:
	// db
	// false
}

func Example_resolve() {
	_ = os.Setenv("SECRET_EXAMPLE_TOKEN", "from-env")
	defer func() { _ = os.Unsetenv("SECRET_EXAMPLE_TOKEN") }()

	dir, _ := os.MkdirTemp("", "secret-example")
	defer func() { _ = os.RemoveAll(dir) }()
	path := filepath.Join(dir, "api_key")
	_ = os.WriteFile(path, []byte("from-file\n"), 0o600)

	type Config struct {
		Token  secret.Secret `json:"token"`
		APIKey secret.Secret `json:"api_key"`
		DSN    secret.Secret `json:"dsn"`
		Plain  secret.Secret `json:"plain"`
	}
	raw, _ := json.Marshal(map[string]string{
		"token":   "env:SECRET_EXAMPLE_TOKEN",
		"api_key": "file:" + path,
		"dsn":     "postgres://user:pw@host/db",
		"plain":   "vault:not-registered",
	})

	var cfg Config
	if err := json.Unmarshal(raw, &cfg); err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println(cfg.Token.Value())
	fmt.Println(cfg.APIKey.Value())
	fmt.Println(cfg.DSN.Value())
	fmt.Println(cfg.Plain.Value())

	out, _ := json.Marshal(cfg)
	fmt.Println(string(out))
	// Output:
	// from-env
	// from-file
	// postgres://user:pw@host/db
	// vault:not-registered
	// {"token":"[redacted]","api_key":"[redacted]","dsn":"[redacted]","plain":"[redacted]"}
}

func ExampleSecret_UnmarshalText() {
	var s secret.Secret
	err := s.UnmarshalText([]byte("env:SECRET_EXAMPLE_NOT_SET"))
	fmt.Println(err)

	err = s.UnmarshalText([]byte("file:/nonexistent/secret"))
	fmt.Println(err != nil && strings.HasPrefix(err.Error(), `secret file "/nonexistent/secret": `))
	// Output:
	// secret env var "SECRET_EXAMPLE_NOT_SET" is not set
	// true
}

func ExampleRegister() {
	secret.Register("upper", func(value string) (string, error) {
		return strings.ToUpper(value), nil
	})

	var s secret.Secret
	if err := s.UnmarshalText([]byte("upper:abc:def")); err != nil {
		fmt.Println(err)
		return
	}
	// The resolver gets everything after the first colon.
	fmt.Println(s.Value())
	// Output: ABC:DEF
}
