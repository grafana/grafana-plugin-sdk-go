package testapp

import (
	"context"
	"time"

	"github.com/grafana/grafana-plugin-sdk-go/v3/logging"
)

const (
	// tickerName names the ticker runnable, for GF_APP_TARGET.
	tickerName = "ticker"
	// tickInterval is how often the ticker ticks.
	tickInterval = 30 * time.Second
)

// ticker is the app's background work: it logs and counts a tick every 30 seconds.
//
// plugin.Run starts an app's runnables only when the app can reach Grafana's API server
// (GF_API_ACCESS_*), since background work usually calls it. Without it, as under the dev
// server, the ticker does not run.
type ticker struct {
	interval time.Duration
}

func newTicker() *ticker { return &ticker{interval: tickInterval} }

// Run ticks until ctx is done.
func (t *ticker) Run(ctx context.Context) error {
	logger := logging.FromContext(ctx).With("runnable", tickerName)
	logger.Info("Ticker started", "interval", t.interval.String())
	tick := time.NewTicker(t.interval)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			logger.Info("Ticker stopped")
			return nil
		case <-tick.C:
			tickerTicks.Inc()
			logger.Debug("Tick")
		}
	}
}
