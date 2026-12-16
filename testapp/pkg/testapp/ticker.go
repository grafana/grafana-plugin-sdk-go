package testapp

import (
	"context"
	"errors"
	"sync/atomic"
	"time"

	"github.com/grafana/grafana-plugin-sdk-go/v4/logging"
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
	lastTick atomic.Int64
}

func newTicker() *ticker { return &ticker{interval: tickInterval} }

func (*ticker) Target() string { return tickerName }

// Run ticks until ctx is done.
func (t *ticker) Run(ctx context.Context) error {
	t.lastTick.Store(time.Now().UnixNano())
	defer t.lastTick.Store(0)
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
			t.lastTick.Store(time.Now().UnixNano())
			tickerTicks.Inc()
			logger.Debug("Tick")
		}
	}
}

// HealthCheck reports a stopped ticker or one that has missed two intervals.
func (t *ticker) HealthCheck(context.Context) error {
	last := t.lastTick.Load()
	if last == 0 {
		return errors.New("ticker is not running")
	}
	if time.Since(time.Unix(0, last)) > 2*t.interval {
		return errors.New("ticker has stopped ticking")
	}
	return nil
}
