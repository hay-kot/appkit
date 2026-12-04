package plugs_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/hay-kot/appkit/plugs"
)

func TestManager_NonPositiveTimeoutWaitsWithoutLimit(t *testing.T) {
	for _, d := range []time.Duration{0, -time.Second} {
		t.Run(fmt.Sprint(d), func(t *testing.T) {
			mgr := newTestManager(t, plugs.WithTimeout(d))
			mgr.AddFunc("slow-stop", func(ctx context.Context) error {
				<-ctx.Done()
				time.Sleep(30 * time.Millisecond)
				return nil
			})
			go func() {
				time.Sleep(10 * time.Millisecond)
				mgr.Shutdown()
			}()

			if err := mgr.Start(context.Background()); err != nil {
				t.Errorf("want nil with timeout %v, got %v", d, err)
			}
		})
	}
}
