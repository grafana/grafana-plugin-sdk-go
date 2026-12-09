package nats

import (
	"context"
	"testing"
	"time"

	natsserver "github.com/nats-io/nats-server/v2/server"
	natsclient "github.com/nats-io/nats.go"
	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/grafana/grafana-plugin-sdk-go/v3/resourcebus"
)

func TestLiveDropSignalsRecoveryAfterNATSClearsSlowConsumer(t *testing.T) {
	conn := connectInProcess(t)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	started, resume := make(chan struct{}), make(chan struct{}, 1)
	defer close(resume)
	const subject = "changes.widgets"
	bus, err := NewSubscriber(conn, func(schema.GroupVersionResource, string) string { return subject },
		func(_ string, data []byte) (resourcebus.Event, error) {
			if string(data) == "hold" {
				close(started)
				select {
				case <-resume:
				case <-ctx.Done():
				}
			}
			return resourcebus.Event{Name: string(data)}, nil
		})
	require.NoError(t, err)
	recovered := make(chan struct{}, 1)
	sub, err := bus.Subscribe(ctx, schema.GroupVersionResource{}, "", func(context.Context, resourcebus.Event) {},
		resourcebus.WithOnOverflow(func() {
			select {
			case recovered <- struct{}{}:
			default:
			}
		}))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, sub.Close()) })
	require.NoError(t, sub.WaitReady(ctx))
	raw := sub.(*subscription).raw
	require.NoError(t, raw.SetPendingLimits(10, 8))
	require.NoError(t, conn.Publish(subject, []byte("hold")))
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal("delivery did not start")
	}

	// The larger payload exceeds the byte limit. The small payload fits,
	// clearing the slow-consumer flag before the delivery loop reads again.
	require.NoError(t, conn.Publish(subject, []byte("too large")))
	require.NoError(t, conn.Publish(subject, []byte("fits")))
	require.NoError(t, conn.FlushWithContext(ctx))
	require.ErrorIs(t, conn.LastError(), natsclient.ErrSlowConsumer)
	resume <- struct{}{}
	select {
	case <-recovered:
	case <-time.After(time.Second):
		t.Fatal("live drop did not trigger recovery")
	}
}

func TestReplayVerificationRetriesFlushDeadline(t *testing.T) {
	conn := connectInProcess(t)
	raw, err := conn.SubscribeSync("changes.widgets")
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	require.NoError(t, conn.FlushWithContext(ctx))
	require.NoError(t, conn.ForceReconnect())
	require.Eventually(t, func() bool {
		return conn.IsConnected() && conn.Stats().Reconnects > 0
	}, time.Second, time.Millisecond)

	sub := subscription{conn: conn, raw: raw, ctx: ctx}
	var verified uint64
	calls := 0
	_, recovered, err := sub.verifyReconnect(&verified, func() error {
		calls++
		if calls == 1 {
			return context.DeadlineExceeded
		}
		return conn.FlushWithContext(ctx)
	})
	require.NoError(t, err)
	require.True(t, recovered)
	require.Equal(t, 2, calls)
	require.Equal(t, conn.Stats().Reconnects, verified)
	require.True(t, raw.IsValid())
}

func TestCloseReleasesPendingMessagesDuringDrain(t *testing.T) {
	conn := connectInProcess(t, natsclient.DrainTimeout(800*time.Millisecond))
	const subject = "changes.widgets"
	started, resume := make(chan struct{}), make(chan struct{})
	defer close(resume)
	bus, err := NewSubscriber(conn, func(schema.GroupVersionResource, string) string { return subject },
		func(_ string, data []byte) (resourcebus.Event, error) {
			if string(data) == "hold" {
				close(started)
				<-resume
			}
			return resourcebus.Event{}, nil
		})
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	sub, err := bus.Subscribe(ctx, schema.GroupVersionResource{}, "", func(context.Context, resourcebus.Event) {})
	require.NoError(t, err)
	require.NoError(t, sub.WaitReady(ctx))
	require.NoError(t, conn.Publish(subject, []byte("hold")))
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal("delivery did not start")
	}
	require.NoError(t, conn.Publish(subject, []byte("queued")))
	require.NoError(t, conn.FlushWithContext(ctx))
	pending, _, err := sub.(*subscription).raw.Pending()
	require.NoError(t, err)
	require.Equal(t, 1, pending)

	require.NoError(t, conn.Drain())
	require.NoError(t, sub.Close())
	require.Eventually(t, conn.IsClosed, time.Second, time.Millisecond)
	require.NotErrorIs(t, conn.LastError(), natsclient.ErrDrainTimeout)
}

func connectInProcess(t *testing.T, opts ...natsclient.Option) *natsclient.Conn {
	t.Helper()
	server, err := natsserver.NewServer(&natsserver.Options{DontListen: true})
	require.NoError(t, err)
	go server.Start()
	t.Cleanup(server.WaitForShutdown)
	t.Cleanup(server.Shutdown)
	require.True(t, server.ReadyForConnections(time.Second))

	opts = append([]natsclient.Option{natsclient.InProcessServer(server), natsclient.PermissionErrOnSubscribe(true),
		natsclient.ErrorHandler(func(*natsclient.Conn, *natsclient.Subscription, error) {})}, opts...)
	conn, err := natsclient.Connect("", opts...)
	require.NoError(t, err)
	t.Cleanup(conn.Close)
	return conn
}
