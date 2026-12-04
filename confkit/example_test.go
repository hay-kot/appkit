package confkit_test

import (
	"fmt"
	"time"

	"github.com/hay-kot/appkit/confkit"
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
