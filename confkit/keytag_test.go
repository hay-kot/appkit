package confkit_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/hay-kot/appkit/confkit"
)

type yamlLink struct {
	Label string `yaml:"title"`
	URL   string
}

type yamlLogging struct {
	Level string `yaml:"lvl"`
}

type YAMLCommon struct {
	Region string `yaml:"zone"`
}

type yamlConfig struct {
	Environment string        `yaml:"mode"`
	Telemetry   yamlTelemetry `yaml:"opentelemetry"`
	Logging     yamlLogging   `yaml:",inline"`
	Internal    string        `yaml:"-"`
	Hidden      yamlLogging   `yaml:"-"`
	Port        int           `yaml:",omitempty"`
	Owner       string        `yaml:"owner"         conf:"owner_name"`
	Token       string        `yaml:"-"             conf:"token"`
	Links       []yamlLink    `yaml:"admin_links"`
	Untagged    string
	Regions     map[string]string `yaml:"regions"`
	YAMLCommon  `yaml:",inline"`
	YAMLHidden  `yaml:"-"`
}

type YAMLHidden struct {
	SecretZone string
}

type yamlTelemetry struct {
	Endpoint string `yaml:"collector"`
}

func loadYAMLConfig(t *testing.T, opts ...confkit.Option) (yamlConfig, error) {
	t.Helper()
	return confkit.Load[yamlConfig](append([]confkit.Option{confkit.WithTestOutput(&strings.Builder{}, "app")}, opts...)...)
}

func TestKeyTagNames(t *testing.T) {
	file := writeFile(t, "c.json", `{
		"mode": "prod",
		"opentelemetry": {"collector": "otel:4317"},
		"lvl": "debug",
		"port": 8080,
		"owner_name": "conf-wins",
		"token": "conf-wins-over-dash",
		"admin_links": [{"title": "Home", "url": "/"}],
		"untagged": "derived",
		"regions": {"eu": "x"},
		"zone": "eu-1"
	}`)

	cfg, err := loadYAMLConfig(t, confkit.WithFile(files(file), confkit.KeyTag("yaml"), confkit.Strict()))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	want := yamlConfig{
		Environment: "prod",
		Telemetry:   yamlTelemetry{Endpoint: "otel:4317"},
		Logging:     yamlLogging{Level: "debug"},
		Port:        8080,
		Owner:       "conf-wins",
		Token:       "conf-wins-over-dash",
		Links:       []yamlLink{{Label: "Home", URL: "/"}},
		Untagged:    "derived",
		Regions:     map[string]string{"eu": "x"},
		YAMLCommon:  YAMLCommon{Region: "eu-1"},
	}
	if !reflect.DeepEqual(cfg, want) {
		t.Errorf("got  %+v\nwant %+v", cfg, want)
	}
}

func TestKeyTagUnknownKeys(t *testing.T) {
	tests := []struct {
		name, body, key string
	}{
		{"derived name of a renamed field", `{"environment": "prod"}`, "environment"},
		{"dash field", `{"internal": "x"}`, "internal"},
		{"dash section", `{"hidden": {"lvl": "x"}}`, "hidden"},
		{"field of a dash embedded struct", `{"secret_zone": "x"}`, "secret_zone"},
		{"key tag name when conf names the field", `{"owner": "x"}`, "owner"},
		{"inline section name", `{"logging": {"lvl": "x"}}`, "logging"},
		{"derived name inside a renamed section", `{"opentelemetry": {"endpoint": "x"}}`, "opentelemetry.endpoint"},
		{"derived name inside a list element", `{"admin_links": [{"label": "x"}]}`, "label"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			file := writeFile(t, "c.json", tt.body)
			_, err := loadYAMLConfig(t, confkit.WithFile(files(file), confkit.KeyTag("yaml"), confkit.Strict()))
			if err == nil || !strings.Contains(err.Error(), tt.key+": ") || !strings.Contains(err.Error(), "unknown key") {
				t.Errorf("want unknown key %q, got %v", tt.key, err)
			}
		})
	}
}

func TestKeyTagKeepsEnvAndFlagNames(t *testing.T) {
	cfg, err := loadYAMLConfig(t,
		confkit.WithFile(confkit.KeyTag("yaml")),
		confkit.WithEnv("APP", []string{"APP_ENVIRONMENT=prod", "APP_INTERNAL=env-set", "APP_TELEMETRY_ENDPOINT=otel"}),
		confkit.WithArgs([]string{"-logging-level", "warn", "-hidden-level", "info"}),
	)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Environment != "prod" || cfg.Internal != "env-set" || cfg.Telemetry.Endpoint != "otel" ||
		cfg.Logging.Level != "warn" || cfg.Hidden.Level != "info" {
		t.Errorf("env and flags should derive from the field path, got %+v", cfg)
	}
}

func TestKeyTagOnlyAppliesToItsLayer(t *testing.T) {
	file := writeFile(t, "c.json", `{"mode": "from-tag", "environment": "from-derived"}`)
	cfg, err := loadYAMLConfig(t, confkit.WithFile(files(file)))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Environment != "from-derived" {
		t.Errorf("without KeyTag the yaml tag should not apply, got %q", cfg.Environment)
	}

	_, err = loadYAMLConfig(t, confkit.WithFile(confkit.KeyTag("yaml")), confkit.WithMap("m", map[string]any{"mode": "x"}))
	if err == nil || !strings.Contains(err.Error(), "mode: map m: unknown key") {
		t.Errorf("WithMap should keep derived keys, got %v", err)
	}
}

func TestKeyTagErrors(t *testing.T) {
	type Collide struct {
		A string `yaml:"same"`
		B string `yaml:"same"`
	}
	_, err := confkit.Load[Collide](confkit.WithFile(confkit.KeyTag("yaml")))
	if err == nil || !strings.Contains(err.Error(), `file key "same" is used by both A and B`) {
		t.Errorf("key collision: got %v", err)
	}
	if _, err := confkit.Load[Collide](confkit.WithFile()); err != nil {
		t.Errorf("without KeyTag the yaml names should not collide, got %v", err)
	}

	type InlineLeaf struct {
		M map[string]string `yaml:",inline"`
	}
	_, err = confkit.Load[InlineLeaf](confkit.WithFile(confkit.KeyTag("yaml")))
	if err == nil || !strings.Contains(err.Error(), "M: yaml tag option inline is only supported on struct fields") {
		t.Errorf("inline leaf: got %v", err)
	}

	type Dotted struct {
		A string `yaml:"a.b"`
	}
	_, err = confkit.Load[Dotted](confkit.WithFile(confkit.KeyTag("yaml")))
	if err == nil || !strings.Contains(err.Error(), `yaml tag name "a.b" contains a dot`) {
		t.Errorf("dotted name: got %v", err)
	}
}

func TestKeyTagUsage(t *testing.T) {
	var out strings.Builder
	_, err := confkit.Load[yamlConfig](
		confkit.WithTestOutput(&out, "app"),
		confkit.WithFile(confkit.KeyTag("yaml")),
		confkit.WithArgs([]string{"-h"}),
	)
	if err == nil {
		t.Fatal("want ErrHelp")
	}
	got := out.String()
	for _, want := range []string{"File keys follow the yaml struct tags", "telemetry (file: opentelemetry)"} {
		if !strings.Contains(got, want) {
			t.Errorf("help should contain %q:\n%s", want, got)
		}
	}
	for _, unwanted := range []string{"snake_case", "(file: telemetry)", "logging (file:", "hidden (file:"} {
		if strings.Contains(got, unwanted) {
			t.Errorf("help should not contain %q:\n%s", unwanted, got)
		}
	}
}
