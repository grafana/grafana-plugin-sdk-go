package testapp

import (
	"context"
	"errors"
	"sync/atomic"
	"time"

	"github.com/grafana/grafana-plugin-sdk-go/v3/logging"
)

const (
	// Named sample tasks, selectable through GF_APP_TARGET.
	watcherName    = "watcher"
	reconcilerName = "reconciler"

	// tickInterval is how often the ticker ticks.
	tickInterval = 5 * time.Minute
)

// ticker demonstrates background work by logging every five minutes.
// The watcher and reconciler samples do not watch or reconcile resources.
type ticker struct {
	target   string
	interval time.Duration
	lastTick atomic.Int64
}

func newTicker(target string) *ticker { return &ticker{target: target, interval: tickInterval} }

func (t *ticker) Target() string { return t.target }

// Run ticks until ctx is done.
func (t *ticker) Run(ctx context.Context) error {
	t.lastTick.Store(time.Now().UnixNano())
	defer t.lastTick.Store(0)
	logger := logging.FromContext(ctx).With("runnable", t.target)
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
			logger.Info("Tick")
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
