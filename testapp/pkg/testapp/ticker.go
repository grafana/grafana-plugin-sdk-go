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
type ticker struct {
	interval time.Duration
}

func newTicker() *ticker { return &ticker{interval: tickInterval} }

func (*ticker) Target() string { return tickerName }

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
