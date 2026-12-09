package nats_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	natsserver "github.com/nats-io/nats-server/v2/server"
	natsclient "github.com/nats-io/nats.go"
	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/grafana/grafana-plugin-sdk-go/v3/resourcebus"
	natsbus "github.com/grafana/grafana-plugin-sdk-go/v3/resourcebus/nats"
)

var testGVR = schema.GroupVersionResource{Group: "example.com", Version: "v1", Resource: "widgets"}

const testSubject = "changes.example.com.v1.widgets.default"

func TestSubscriberDelivery(t *testing.T) {
	tests := []struct {
		name  string
		group resourcebus.Group
		count int
	}{
		{name: "broadcast", count: 2},
		{name: "queue default", group: resourcebus.Group{Name: "workers"}, count: 1},
		{name: "queue round robin", group: resourcebus.Group{Name: "workers", Delivery: resourcebus.GroupDeliveryRoundRobin}, count: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			url := startServer(t)
			publisher := connect(t, url)
			first, second := connect(t, url), connect(t, url)
			events := make(chan resourcebus.Event, 8)
			for _, conn := range []*natsclient.Conn{first, second} {
				subscribe(t, t.Context(), newSubscriber(t, conn), events, resourcebus.WithGroup(tt.group))
			}

			// A mismatched subject and a decoder error must not reach handlers.
			require.NoError(t, publisher.Publish("changes.example.com.v1.widgets.other", []byte("other")))
			require.NoError(t, publisher.Publish(testSubject, nil))
			require.NoError(t, publisher.Publish(testSubject, []byte("one")))

			for range tt.count {
				require.Equal(t, resourcebus.Event{
					Verb: resourcebus.VerbAdded, Namespace: "default", Name: "one", ResourceVersion: "44",
				}, receiveEvent(t, events))
			}
			select {
			case extra := <-events:
				t.Fatalf("unexpected extra event: %+v", extra)
			case <-time.After(50 * time.Millisecond):
			}
		})
	}
}

func TestQueueGroupsAreScopedToTheNamespace(t *testing.T) {
	conn := connect(t, startServer(t))
	bus := newSubscriber(t, conn)
	delivered := make(chan string, 2)
	for _, namespace := range []string{"", "default"} {
		sub := openSubscription(t, t.Context(), bus, namespace, func(_ context.Context, _ resourcebus.Event) {
			delivered <- namespace
		}, resourcebus.WithGroup(resourcebus.Group{Name: "workers"}))
		require.NoError(t, waitReady(t.Context(), sub))
	}
	require.NoError(t, conn.Publish(testSubject, []byte("one")))
	require.ElementsMatch(t, []string{"", "default"}, []string{
		receiveEvent(t, delivered), receiveEvent(t, delivered),
	})
}

func TestSubscriberJoinsExistingQueueGroup(t *testing.T) {
	url := startServer(t)
	legacy, sdk := connect(t, url), connect(t, url)
	const group = "existing-workers"
	delivered := make(chan string, 2)
	_, err := legacy.QueueSubscribe(testSubject, group, func(msg *natsclient.Msg) {
		delivered <- string(msg.Data)
	})
	require.NoError(t, err)
	require.NoError(t, legacy.FlushTimeout(time.Second))
	bus, err := natsbus.NewSubscriber(sdk, subjectFor, decode, natsbus.WithQueueGroupName(
		func(group string, _ schema.GroupVersionResource, _ string) string { return group },
	))
	require.NoError(t, err)
	sub := openSubscription(t, t.Context(), bus, "default", func(_ context.Context, event resourcebus.Event) {
		delivered <- event.Name
	}, resourcebus.WithGroup(resourcebus.Group{Name: group}))
	require.NoError(t, waitReady(t.Context(), sub))

	require.NoError(t, legacy.Publish(testSubject, []byte("one")))
	require.Equal(t, "one", receiveEvent(t, delivered))
	select {
	case extra := <-delivered:
		t.Fatalf("message delivered to two queue groups: %s", extra)
	case <-time.After(50 * time.Millisecond):
	}
}

func TestSubscriptionCleanup(t *testing.T) {
	for _, byContext := range []bool{false, true} {
		t.Run(fmt.Sprintf("by context %t", byContext), func(t *testing.T) {
			conn := connect(t, startServer(t))
			ctx, cancel := context.WithCancel(t.Context())
			t.Cleanup(cancel)
			events := make(chan resourcebus.Event, 1)
			sub := subscribe(t, ctx, newSubscriber(t, conn), events)
			if byContext {
				cancel()
			} else {
				require.NoError(t, sub.Close())
			}
			require.Eventually(t, func() bool {
				return conn.NumSubscriptions() == 0
			}, time.Second, time.Millisecond)
			require.NoError(t, sub.Close())
			require.True(t, conn.IsConnected())

			require.Error(t, waitReady(t.Context(), sub))
		})
	}
}

func TestSubscriptionReconnect(t *testing.T) {
	url := startServer(t)
	conn := connect(t, url)
	publisher := connect(t, url)
	bus := newSubscriber(t, conn)
	events := make(chan resourcebus.Event, 1)
	reconnects := make(chan struct{}, 2)
	sub := subscribe(t, t.Context(), bus, events, resourcebus.WithOnReconnect(func() { reconnects <- struct{}{} }))

	// ForceReconnect retains the connection and resubscribes on the same core server.
	require.NoError(t, conn.ForceReconnect())
	receiveEvent(t, reconnects)
	require.NoError(t, publisher.Publish(testSubject, []byte("one")))
	require.Equal(t, "one", receiveEvent(t, events).Name)

	require.NoError(t, sub.Close())
	reconnected := conn.StatusChanged(natsclient.CONNECTED)
	t.Cleanup(func() { conn.RemoveStatusListener(reconnected) })
	require.NoError(t, conn.ForceReconnect())
	receiveEvent(t, reconnected)
	select {
	case <-reconnects:
		t.Fatal("closed subscription received a reconnect notification")
	case <-time.After(50 * time.Millisecond):
	}
}

func TestSubscriptionSurvivesInterruptedReconnectCheck(t *testing.T) {
	url := startServer(t)
	dialer := &pingGateDialer{pings: make(chan struct{}, 10), gateDial: 2}
	conn := connect(t, url, natsclient.SetCustomDialer(dialer), natsclient.ReconnectWait(10*time.Millisecond))
	publisher := connect(t, url)
	events := make(chan resourcebus.Event, 1)
	reconnects := make(chan struct{}, 2)
	subscribe(t, t.Context(), newSubscriber(t, conn), events, resourcebus.WithOnReconnect(func() {
		reconnects <- struct{}{}
	}))

	require.NoError(t, conn.ForceReconnect())
	// Withhold the client's automatic flush and the adapter's replay check.
	receiveEvent(t, dialer.pings)
	receiveEvent(t, dialer.pings)
	require.NoError(t, conn.ForceReconnect())

	receiveEvent(t, reconnects)
	require.NoError(t, publisher.Publish(testSubject, []byte("after second reconnect")))
	require.Equal(t, "after second reconnect", receiveEvent(t, events).Name)
}

func TestSubscriptionPermissionOnReconnect(t *testing.T) {
	tests := []struct {
		name        string
		pauseDecode bool
		recover     bool
	}{
		{name: "report denied replay while idle"},
		{name: "suppress recovery while denied", pauseDecode: true},
		{name: "ignore denial from earlier connection", pauseDecode: true, recover: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			allowed := startServer(t, &natsserver.User{Username: "watcher", Password: "test"})
			denied := startServer(t, &natsserver.User{
				Username: "watcher", Password: "test",
				Permissions: &natsserver.Permissions{Subscribe: &natsserver.SubjectPermission{Deny: []string{testSubject}}},
			})
			conn := connect(t, allowed, natsclient.UserInfo("watcher", "test"), natsclient.ReconnectWait(10*time.Millisecond))
			decodeEvent, started, resume := pausingDecoder(t)
			if !tt.pauseDecode {
				decodeEvent = decode
			}
			failures, terminal := make(chan error, 2), make(chan error, 2)
			bus, err := natsbus.NewSubscriber(conn, subjectFor, decodeEvent,
				natsbus.WithSubscriptionErrorHandler(func(err error) { failures <- err }))
			require.NoError(t, err)
			events, recovery := make(chan resourcebus.Event, 2), make(chan struct{}, 2)
			subscribe(t, t.Context(), bus, events,
				resourcebus.WithOnReconnect(func() { recovery <- struct{}{} }),
				resourcebus.WithOnTerminalError(func(err error) { terminal <- err }))

			require.NoError(t, conn.Publish(testSubject, []byte("hold")))
			if tt.pauseDecode {
				receiveEvent(t, started)
			} else {
				require.Equal(t, "hold", receiveEvent(t, events).Name)
			}
			reconnectTo(t, conn, denied)
			require.Eventually(t, func() bool {
				return conn.ConnectedUrl() == denied && errors.Is(conn.LastError(), natsclient.ErrPermissionViolation)
			}, time.Second, time.Millisecond)

			if tt.recover {
				reconnectTo(t, conn, allowed)
				require.Eventually(t, func() bool { return conn.ConnectedUrl() == allowed }, time.Second, time.Millisecond)
				resume()
				receiveEvent(t, recovery)
				require.NoError(t, conn.Publish(testSubject, []byte("after reconnect")))
				require.Equal(t, "hold", receiveEvent(t, events).Name)
				require.Equal(t, "after reconnect", receiveEvent(t, events).Name)
				require.Empty(t, failures)
				require.Empty(t, terminal)
				return
			}

			if tt.pauseDecode {
				select {
				case <-recovery:
					t.Fatal("recovery announced for a denied subscription")
				case <-time.After(100 * time.Millisecond):
				}
				resume()
			}
			err = receiveEvent(t, failures)
			require.ErrorIs(t, err, natsclient.ErrPermissionViolation)
			require.ErrorIs(t, err, resourcebus.ErrSubscriptionRejected)
			require.ErrorIs(t, receiveEvent(t, terminal), resourcebus.ErrSubscriptionRejected)
			require.Eventually(t, func() bool { return conn.NumSubscriptions() == 0 }, time.Second, time.Millisecond)
			require.Empty(t, recovery)
			require.Empty(t, failures)
			require.Empty(t, terminal)
		})
	}
}

func TestSlowConsumerSignalsRecovery(t *testing.T) {
	url := startServer(t)
	dropped := make(chan struct{}, 1)
	conn := connect(t, url, natsclient.SyncQueueLen(1), signalSlowConsumer(dropped))
	publisher := connect(t, url)
	decodeEvent, started, resume := pausingDecoder(t)
	bus, err := natsbus.NewSubscriber(conn, subjectFor, decodeEvent)
	require.NoError(t, err)
	events := make(chan resourcebus.Event, 5)
	overflow, reconnects := make(chan struct{}, 3), make(chan struct{}, 3)
	subscribe(t, t.Context(), bus, events,
		resourcebus.WithOnOverflow(func() { overflow <- struct{}{} }),
		resourcebus.WithOnReconnect(func() { reconnects <- struct{}{} }))

	require.NoError(t, publisher.Publish(testSubject, []byte("hold")))
	receiveEvent(t, started)
	for range 3 {
		require.NoError(t, publisher.Publish(testSubject, []byte("queued")))
	}
	receiveEvent(t, dropped)
	resume()

	receiveEvent(t, overflow)
	require.Equal(t, "hold", receiveEvent(t, events).Name)
	require.Equal(t, "queued", receiveEvent(t, events).Name)
	require.True(t, conn.IsConnected())
	require.Empty(t, reconnects)
}

func TestSlowConsumerBeforeReadySignalsRecovery(t *testing.T) {
	server := startBroker(t)
	url := server.ClientURL()
	dialer := &pingGateDialer{pings: make(chan struct{}, 1), gateDial: 1}
	dropped := make(chan struct{}, 1)
	conn := connect(t, url, natsclient.SetCustomDialer(dialer), natsclient.SyncQueueLen(1), signalSlowConsumer(dropped))
	publisher := connect(t, url)
	before := server.NumSubscriptions()
	overflow := make(chan struct{}, 1)
	sub := openSubscription(t, t.Context(), newSubscriber(t, conn), "default", nil,
		resourcebus.WithOnOverflow(func() { overflow <- struct{}{} }))
	receiveEvent(t, dialer.pings)

	// The SUB has been written, but startup is still waiting for its PONG.
	require.Eventually(t, func() bool {
		return server.NumSubscriptions() > before
	}, time.Second, time.Millisecond)
	for range 2 {
		require.NoError(t, publisher.Publish(testSubject, []byte("one")))
	}
	receiveEvent(t, dropped)
	_, err := dialer.gated.Conn.Write([]byte(natsPing))
	require.NoError(t, err)

	require.NoError(t, waitReady(t.Context(), sub))
	receiveEvent(t, overflow)
}

func TestWaitReadyRejectsDeniedSubscription(t *testing.T) {
	url := startServer(t, &natsserver.User{
		Username: "watcher",
		Password: "test",
		Permissions: &natsserver.Permissions{Subscribe: &natsserver.SubjectPermission{
			Deny: []string{"changes.example.com.v1.widgets.denied"},
		}},
	})
	conn := connect(t, url, natsclient.UserInfo("watcher", "test"))
	bus := newSubscriber(t, conn)
	for _, group := range []resourcebus.Group{{}, {Name: "workers"}} {
		sub := openSubscription(t, t.Context(), bus, "denied", nil,
			resourcebus.WithGroup(group))
		err := waitReady(t.Context(), sub)
		require.ErrorIs(t, err, resourcebus.ErrSubscriptionRejected)
		require.ErrorIs(t, err, natsclient.ErrPermissionViolation)
	}

	// A denial for another subscription must not poison this connection.
	events := make(chan resourcebus.Event, 1)
	subscribe(t, t.Context(), bus, events)
	require.NoError(t, conn.Publish(testSubject, []byte("one")))
	require.Equal(t, "one", receiveEvent(t, events).Name)
}

func TestSubscriberRejectsQueueNamesEscapedInPermissionDenials(t *testing.T) {
	url := startServer(t, &natsserver.User{
		Username: "watcher",
		Password: "test",
		Permissions: &natsserver.Permissions{Subscribe: &natsserver.SubjectPermission{
			Allow: []string{testSubject + " allowed-workers"},
		}},
	})
	for _, tc := range []struct {
		name  string
		queue string
	}{
		{name: "double quote", queue: `existing"workers`},
		{name: "backslash", queue: `existing\workers`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			conn := connect(t, url, natsclient.UserInfo("watcher", "test"))
			bus, err := natsbus.NewSubscriber(conn, subjectFor, decode, natsbus.WithQueueGroupName(
				func(string, schema.GroupVersionResource, string) string { return tc.queue },
			))
			require.NoError(t, err)
			sub, err := bus.Subscribe(t.Context(), testGVR, "default", func(context.Context, resourcebus.Event) {},
				resourcebus.WithGroup(resourcebus.Group{Name: "workers"}))
			if sub != nil {
				t.Cleanup(func() { require.NoError(t, sub.Close()) })
				t.Fatalf("Subscribe accepted queue %q, WaitReady returned %v, broker error: %v",
					tc.queue, waitReady(t.Context(), sub), conn.LastError())
			}
			require.ErrorIs(t, err, resourcebus.ErrSubscriptionRejected)
			require.Zero(t, conn.NumSubscriptions())
		})
	}
}

func TestClosedConnectionRejectsStartup(t *testing.T) {
	url := startServer(t)
	dialer := &pingGateDialer{pings: make(chan struct{}, 1), gateDial: 1}
	conn := connect(t, url, natsclient.SetCustomDialer(dialer))
	bus := newSubscriber(t, conn)
	sub := openSubscription(t, t.Context(), bus, "default", nil)
	receiveEvent(t, dialer.pings)
	conn.Close()

	err := waitReady(t.Context(), sub)
	require.ErrorIs(t, err, natsclient.ErrConnectionClosed)
	require.ErrorIs(t, err, resourcebus.ErrSubscriptionRejected)
	_, err = bus.Subscribe(t.Context(), testGVR, "default", func(context.Context, resourcebus.Event) {})
	require.ErrorIs(t, err, natsclient.ErrConnectionClosed)
	require.ErrorIs(t, err, resourcebus.ErrSubscriptionRejected)
}

func TestInterruptedStartupRemainsRetryable(t *testing.T) {
	dialer := &pingGateDialer{pings: make(chan struct{}, 1), gateDial: 1}
	conn := connect(t, startServer(t), natsclient.SetCustomDialer(dialer), natsclient.ReconnectWait(10*time.Millisecond))
	sub := openSubscription(t, t.Context(), newSubscriber(t, conn), "default", nil)
	receiveEvent(t, dialer.pings)
	require.NoError(t, conn.ForceReconnect())
	err := waitReady(t.Context(), sub)
	require.ErrorIs(t, err, natsclient.ErrConnectionClosed)
	require.NotErrorIs(t, err, resourcebus.ErrSubscriptionRejected)
}

func TestSubscriberRejectsInvalidConfiguration(t *testing.T) {
	bus, err := natsbus.NewSubscriber(nil, nil, nil)
	require.NoError(t, err)
	require.Nil(t, bus)

	url := startServer(t)
	_, err = natsbus.NewSubscriber(connect(t, url, natsclient.PermissionErrOnSubscribe(false)), subjectFor, decode)
	require.Error(t, err)

	conn := connect(t, url)
	_, err = natsbus.NewSubscriber(conn, nil, decode)
	require.Error(t, err)
	_, err = natsbus.NewSubscriber(conn, subjectFor, nil)
	require.Error(t, err)

	events := make(chan resourcebus.Event, 1)
	handler := func(_ context.Context, event resourcebus.Event) { events <- event }
	bus = newSubscriber(t, conn)
	_, err = bus.Subscribe(t.Context(), testGVR, "default", handler,
		resourcebus.WithGroup(resourcebus.Group{Name: "workers", Delivery: "sticky"}))
	require.ErrorIs(t, err, resourcebus.ErrSubscriptionRejected)
	_, err = bus.Subscribe(t.Context(), testGVR, "invalid namespace", handler)
	require.ErrorIs(t, err, resourcebus.ErrSubscriptionRejected)
	require.Zero(t, conn.NumSubscriptions())

	for _, tc := range []struct {
		name  string
		queue string
	}{
		{name: "empty queue name"},
		{name: "queue name with whitespace", queue: "existing workers"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			conn := connect(t, url)
			bus, err := natsbus.NewSubscriber(conn, subjectFor, decode, natsbus.WithQueueGroupName(
				func(string, schema.GroupVersionResource, string) string { return tc.queue },
			))
			require.NoError(t, err)

			sub, err := bus.Subscribe(t.Context(), testGVR, "default", handler,
				resourcebus.WithGroup(resourcebus.Group{Name: "workers", Delivery: resourcebus.GroupDeliveryRoundRobin}))
			require.ErrorIs(t, err, resourcebus.ErrSubscriptionRejected)
			require.Nil(t, sub)
			require.Zero(t, conn.NumSubscriptions())
		})
	}
}

func TestMalformedSubjectLeavesSharedConnectionOpen(t *testing.T) {
	conn := connect(t, startServer(t), natsclient.NoReconnect())
	events := make(chan resourcebus.Event, 1)
	bus, err := natsbus.NewSubscriber(conn, func(schema.GroupVersionResource, string) string {
		return "changes.>"
	}, decode)
	require.NoError(t, err)
	subscribe(t, t.Context(), bus, events)

	for _, malformed := range []string{"changes.>.widgets", "changes..widgets", "changes.\fwidgets", ""} {
		bus, err := natsbus.NewSubscriber(conn, func(schema.GroupVersionResource, string) string {
			return malformed
		}, decode)
		require.NoError(t, err)
		sub, err := bus.Subscribe(t.Context(), testGVR, "default", func(context.Context, resourcebus.Event) {})
		require.ErrorIs(t, err, resourcebus.ErrSubscriptionRejected)
		require.Nil(t, sub)
	}

	require.NoError(t, conn.Publish(testSubject, []byte("still live")))
	require.Equal(t, "still live", receiveEvent(t, events).Name)
}

func newSubscriber(t *testing.T, conn *natsclient.Conn) resourcebus.Subscriber {
	t.Helper()
	bus, err := natsbus.NewSubscriber(conn, subjectFor, decode)
	require.NoError(t, err)
	return bus
}

func subscribe(t *testing.T, ctx context.Context, bus resourcebus.Subscriber, events chan<- resourcebus.Event,
	opts ...resourcebus.SubscribeOption) resourcebus.Subscription {
	t.Helper()
	sub := openSubscription(t, ctx, bus, "default", func(_ context.Context, event resourcebus.Event) {
		events <- event
	}, opts...)
	require.NoError(t, waitReady(ctx, sub))
	return sub
}

func openSubscription(t *testing.T, ctx context.Context, bus resourcebus.Subscriber, namespace string,
	handler func(context.Context, resourcebus.Event), opts ...resourcebus.SubscribeOption) resourcebus.Subscription {
	t.Helper()
	if handler == nil {
		handler = func(context.Context, resourcebus.Event) {}
	}
	sub, err := bus.Subscribe(ctx, testGVR, namespace, handler, opts...)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, sub.Close()) })
	return sub
}

func waitReady(ctx context.Context, sub resourcebus.Subscription) error {
	readyCtx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	return sub.WaitReady(readyCtx)
}

func reconnectTo(t *testing.T, conn *natsclient.Conn, url string) {
	t.Helper()
	require.NoError(t, conn.SetServerPool([]string{url}))
	require.NoError(t, conn.ForceReconnect())
}

func signalSlowConsumer(dropped chan<- struct{}) natsclient.Option {
	return natsclient.ErrorHandler(func(_ *natsclient.Conn, _ *natsclient.Subscription, err error) {
		if errors.Is(err, natsclient.ErrSlowConsumer) {
			select {
			case dropped <- struct{}{}:
			default:
			}
		}
	})
}

func pausingDecoder(t *testing.T) (func(string, []byte) (resourcebus.Event, error), <-chan struct{}, func()) {
	t.Helper()
	started, paused := make(chan struct{}), make(chan struct{})
	resume := sync.OnceFunc(func() { close(paused) })
	t.Cleanup(resume)
	return func(subject string, payload []byte) (resourcebus.Event, error) {
		if string(payload) == "hold" {
			close(started)
			<-paused
		}
		return decode(subject, payload)
	}, started, resume
}

func subjectFor(gvr schema.GroupVersionResource, namespace string) string {
	if namespace == "" {
		namespace = "*"
	}
	return fmt.Sprintf("changes.%s.%s.%s.%s", gvr.Group, gvr.Version, gvr.Resource, namespace)
}

func decode(subject string, payload []byte) (resourcebus.Event, error) {
	if len(payload) == 0 {
		return resourcebus.Event{}, errors.New("invalid change")
	}
	namespace := subject[strings.LastIndexByte(subject, '.')+1:]
	return resourcebus.Event{
		Verb: resourcebus.VerbAdded, Namespace: namespace, Name: string(payload), ResourceVersion: "44",
	}, nil
}

func startServer(t *testing.T, users ...*natsserver.User) string {
	t.Helper()
	return startBroker(t, users...).ClientURL()
}

func startBroker(t *testing.T, users ...*natsserver.User) *natsserver.Server {
	t.Helper()
	return startBrokerWithOptions(t, &natsserver.Options{Users: users})
}

func startBrokerWithOptions(t *testing.T, opts *natsserver.Options) *natsserver.Server {
	t.Helper()
	opts.Host = "127.0.0.1"
	opts.Port = natsserver.RANDOM_PORT
	srv, err := natsserver.NewServer(opts)
	require.NoError(t, err)
	t.Cleanup(srv.WaitForShutdown)
	t.Cleanup(srv.Shutdown)
	go srv.Start()
	require.True(t, srv.ReadyForConnections(5*time.Second))
	return srv
}

func connect(t *testing.T, url string, opts ...natsclient.Option) *natsclient.Conn {
	t.Helper()
	opts = append([]natsclient.Option{natsclient.PermissionErrOnSubscribe(true)}, opts...)
	conn, err := natsclient.Connect(url, opts...)
	require.NoError(t, err)
	t.Cleanup(conn.Close)
	return conn
}

// pingGateDialer lets a test withhold PONG without blocking SUB replay or the
// client's read loop. The initial CONNECT handshake always passes through.
type pingGateDialer struct {
	pings    chan struct{}
	gateDial int
	dials    int
	gated    *pingGateConn
}

func (d *pingGateDialer) Dial(network, address string) (net.Conn, error) {
	conn, err := net.DialTimeout(network, address, time.Second)
	if err != nil {
		return nil, err
	}
	d.dials++
	if d.dials != d.gateDial {
		return conn, nil
	}
	d.gated = &pingGateConn{Conn: conn, pings: d.pings}
	return d.gated, nil
}

const natsPing = "PING\r\n"

type pingGateConn struct {
	net.Conn
	pings         chan struct{}
	handshakeSent bool
}

func (c *pingGateConn) Write(data []byte) (int, error) {
	if !c.handshakeSent {
		c.handshakeSent = bytes.HasSuffix(data, []byte(natsPing))
		return c.Conn.Write(data)
	}
	withoutPings := data
	for bytes.HasSuffix(withoutPings, []byte(natsPing)) {
		withoutPings = withoutPings[:len(withoutPings)-len(natsPing)]
	}
	if len(withoutPings) != 0 {
		if n, err := c.Conn.Write(withoutPings); err != nil {
			return n, err
		}
	}
	for range (len(data) - len(withoutPings)) / len(natsPing) {
		select {
		case c.pings <- struct{}{}:
		default:
		}
	}
	return len(data), nil
}

func receiveEvent[T any](t *testing.T, events <-chan T) T {
	t.Helper()
	select {
	case event := <-events:
		return event
	case <-time.After(time.Second):
		t.Fatal("subscription did not deliver an event")
		var zero T
		return zero
	}
}
