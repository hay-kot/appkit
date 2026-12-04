package confkit_test

import (
	"bytes"
	"flag"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/hay-kot/appkit/confkit"
	"github.com/hay-kot/appkit/secret"
)

var update = flag.Bool("update", false, "rewrite golden files")

type AppEnv string

// Level stands in for zerolog.Level: a TextUnmarshaler, shown as "value".
type Level int8

func (l *Level) UnmarshalText(b []byte) error {
	*l = Level(len(b))
	return nil
}

// TallyConfig mirrors tally's API config as the proposal ports it.
type TallyConfig struct {
	App            TallyApp
	Security       TallySecurity
	Postgres       TallyPostgres
	Web            TallyWeb
	Logs           TallyLogs `env:"LOG"`
	Mailer         TallyMailer
	OpenTelemetry  TallyOTel `conf:"opentelemetry" env:"OTEL" flag:"otel"`
	TransferLinker TallyTransferLinker
	OIDC           TallyOIDC
}

type TallyApp struct {
	BaseURL                  string `default:"http://localhost:3000"       env:"BASE_URL"                            help:"public URL of the web app"`
	Mode                     AppEnv `default:"development"                 env:"ENV"                                 help:"development or production"`
	WorkerConcurrency        int    `default:"20"                          env:"WORKER_CONCURRENCY"                  help:"background job workers"`
	DisableEmailVerification bool   `env:"AUTH_DISABLE_EMAIL_VERIFICATION" help:"skip email verification on sign-up"`
}

type TallySecurity struct {
	JWTSecret     secret.Secret `default:"jwtSecret"                           help:"HMAC key for session tokens"`
	EncryptionKey secret.Secret `help:"encrypts SimpleFIN access URLs at rest"`
}

type TallyPostgres struct {
	Database string        `default:"tally_dev" help:"database name"`
	User     string        `default:"postgres"  help:"database user"`
	Password secret.Secret `default:"postgres"  help:"database password"`
	Host     string        `default:"127.0.0.1" help:"database host"`
	Port     string        `default:"6641"      help:"database port"`
	SSLMode  string        `default:"disable"   help:"libpq sslmode"`
}

type TallyWeb struct {
	Host           string   `default:"0.0.0.0" help:"listen address"`
	Port           string   `default:"6642"    help:"listen port"`
	AllowedOrigins []string `default:"*"       help:"CORS origins, comma-separated or repeated"`
	IdleTimeout    int      `default:"30"      help:"idle timeout in seconds"`
	ReadTimeout    int      `default:"10"      help:"read timeout in seconds"`
	WriteTimeout   int      `default:"20"      help:"write timeout in seconds"`
}

type TallyLogs struct {
	Level  Level  `default:"debug"   help:"zerolog level"`
	Format string `default:"console" help:"console or json"`
}

type TallyMailer struct {
	Host     string        `default:"127.0.0.1"         help:"SMTP host"`
	Port     int           `default:"1025"              help:"SMTP port"`
	Username string        `help:"SMTP username"`
	Password secret.Secret `help:"SMTP password"`
	From     string        `default:"noreply@localhost" help:"From address"`
}

type TallyOTel struct {
	Enable           bool   `help:"export traces and metrics"`
	ServiceName      string `default:"tally-api"`
	ServiceNamespace string
	Environment      string        `default:"development"`
	ExporterEndpoint string        `default:"localhost:4317" env:"OTEL_EXPORTER_ENDPOINT,$OTEL_EXPORTER_OTLP_ENDPOINT" help:"OTLP gRPC endpoint"`
	ExporterInsecure bool          `default:"true"           help:"disable TLS to the exporter"`
	SampleRate       float64       `default:"1"              help:"0 to 1"`
	BatchTimeout     time.Duration `default:"5s"`
	EnableLogs       bool          `help:"export logs too"`
}

type TallyTransferLinker struct {
	DateWindowDays  int   `default:"3" help:"max days between the two sides of a transfer"`
	AmountDiffCents int64 `default:"0" help:"max amount difference in cents, 0 is an exact match"`
}

type TallyOIDC struct {
	Enabled        bool `help:"enable OpenID Connect login"`
	IssuerURL      secret.Secret
	ClientID       secret.Secret
	ClientSecret   secret.Secret `help:"empty for public clients"`
	RedirectURL    string
	ProviderName   string   `default:"SSO"                                      help:"login button label"`
	Scopes         []string `help:"defaults to openid,email,profile when empty"`
	UserinfoClaims bool     `help:"merge claims from the UserInfo endpoint"`
}

func tallyLoader(args []string) *confkit.Loader[TallyConfig] {
	return confkit.New[TallyConfig](
		confkit.WithTestOutput(&bytes.Buffer{}, "tally-api"),
		confkit.WithDescription("tally API server"),
		confkit.WithDefaults(),
		confkit.WithEnv("TALLY", nil),
		confkit.WithFile(confkit.JSON, confkit.PathFlag("config")),
		confkit.WithArgs(args),
	)
}

func TestUsageGolden(t *testing.T) {
	var out bytes.Buffer
	tallyLoader(nil).Usage(&out)
	golden(t, "tally_help.golden", out.Bytes())
}

func TestUsageWithoutArgs(t *testing.T) {
	var out bytes.Buffer
	confkit.New[TallyConfig](
		confkit.WithTestOutput(&bytes.Buffer{}, "tally-worker"),
		confkit.WithDefaults(),
		confkit.WithEnv("TALLY", nil),
	).Usage(&out)
	golden(t, "tally_env_help.golden", out.Bytes())
}

func TestTallyDefaultsLoad(t *testing.T) {
	cfg, err := tallyLoader(nil).Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Postgres.Port != "6641" || cfg.OpenTelemetry.BatchTimeout != 5*time.Second || !cfg.OpenTelemetry.ExporterInsecure {
		t.Errorf("defaults not applied: %+v", cfg)
	}
	if cfg.Security.JWTSecret.Value() != "jwtSecret" {
		t.Errorf("secret default: got %q", cfg.Security.JWTSecret.Value())
	}
}

func golden(t *testing.T, name string, got []byte) {
	t.Helper()
	path := filepath.Join("testdata", name)
	if *update {
		if err := os.WriteFile(path, got, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run go test -update to create it)", err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("%s mismatch (run go test -update to accept)\n--- got\n%s\n--- want\n%s", name, got, want)
	}
}
