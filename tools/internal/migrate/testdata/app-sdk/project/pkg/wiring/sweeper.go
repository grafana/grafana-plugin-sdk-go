package wiring

import "context"

// sweeper removes stale widgets. It names its own target, and migrate adds its health check.
type sweeper struct{}

// Target names the sweeper.
func (*sweeper) Target() string { return "sweeper" }

func (*sweeper) Run(ctx context.Context) error {
	<-ctx.Done()
	return nil
}
