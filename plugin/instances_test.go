package plugin

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/grafana/grafana-plugin-sdk-go/v3/genproto/v3/plugin"
	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/grpcplugin"
)

func instanceParent(name string) *pluginproto.ResourceObject {
	return pluginproto.ResourceObject_builder{
		Namespace: new("tenant-a"), Group: new("example.grafana.app"), Version: new("v1"),
		Resource: new("settings"), Name: new(name), Rv: new("1"), Raw: []byte(`{"spec":{}}`),
	}.Build()
}

func instanceManager(t *testing.T, capacity int, factory InstanceFactory) *InstanceManager {
	t.Helper()
	m, err := NewInstanceManager(Handlers{}, factory, WithInstanceCapacity(capacity))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, m.Close()) })
	return m
}

func TestInstanceConfig(t *testing.T) {
	_, err := NewInstanceManager(Handlers{}, nil)
	require.ErrorContains(t, err, "factory")
	_, err = NewInstanceManager(Handlers{}, func(context.Context, *pluginproto.ResourceObject) (ResourceHandlers, error) {
		return ResourceHandlers{}, nil
	}, WithInstanceCapacity(-1))
	require.ErrorContains(t, err, "capacity")
	m := instanceManager(t, 0, func(context.Context, *pluginproto.ResourceObject) (ResourceHandlers, error) {
		return ResourceHandlers{}, nil
	})
	require.Equal(t, 128, m.capacity)
}

func TestInstanceKeyAndParentCopy(t *testing.T) {
	var made atomic.Int32
	m := instanceManager(t, 20, func(_ context.Context, parent *pluginproto.ResourceObject) (ResourceHandlers, error) {
		made.Add(1)
		parent.SetRaw([]byte(`{"changed":true}`))
		parent.SetName("changed")
		parent.GetDecryptedSecureValues()["password"] = "changed"
		return ResourceHandlers{}, nil
	})
	parent := instanceParent("a")
	parent.SetDecryptedSecureValues(map[string]string{"password": "original"})
	before := proto.Clone(parent)
	use := func(obj *pluginproto.ResourceObject) {
		t.Helper()
		entry, err := m.acquire(t.Context(), obj)
		require.NoError(t, err)
		m.release(entry)
	}
	use(parent)
	use(parent)
	require.EqualValues(t, 1, made.Load())
	require.True(t, proto.Equal(parent, before))
	for _, change := range []func(*pluginproto.ResourceObject){
		func(p *pluginproto.ResourceObject) { p.SetNamespace("tenant-b") },
		func(p *pluginproto.ResourceObject) { p.SetGroup("other.grafana.app") },
		func(p *pluginproto.ResourceObject) { p.SetResource("other-settings") },
		func(p *pluginproto.ResourceObject) { p.SetName("b") },
		func(p *pluginproto.ResourceObject) { p.SetRv("2") },
		func(p *pluginproto.ResourceObject) { p.SetVersion("v2") },
	} {
		obj := proto.Clone(parent).(*pluginproto.ResourceObject)
		change(obj)
		use(obj)
	}
	require.EqualValues(t, 7, made.Load())
	for _, field := range []string{"parent", "group", "version", "resource", "name", "rv"} {
		t.Run(field, func(t *testing.T) {
			obj := instanceParent("a")
			switch field {
			case "parent":
				obj = nil
			case "group":
				obj.SetGroup("")
			case "version":
				obj.SetVersion("")
			case "resource":
				obj.SetResource("")
			case "name":
				obj.SetName("")
			case "rv":
				obj.SetRv("")
			}
			_, err := m.acquire(t.Context(), obj)
			require.Equal(t, codes.InvalidArgument, status.Code(err))
		})
	}
}

func TestInstanceLRUAndLeases(t *testing.T) {
	closed := make(chan string, 10)
	var made atomic.Int32
	m := instanceManager(t, 2, func(_ context.Context, parent *pluginproto.ResourceObject) (ResourceHandlers, error) {
		made.Add(1)
		return ResourceHandlers{Close: func() error { closed <- parent.GetName(); return nil }}, nil
	})
	get := func(name string) *instanceEntry {
		t.Helper()
		entry, err := m.acquire(t.Context(), instanceParent(name))
		require.NoError(t, err)
		return entry
	}
	a, b := get("a"), get("b")
	m.release(b)
	touch := get("a")
	m.release(touch)
	c := get("c")
	m.release(c)
	require.Equal(t, "b", receive(t, closed)) // a was touched most recently.
	d := get("d")
	m.release(d) // a is now evicted, but still in use.
	select {
	case name := <-closed:
		t.Fatalf("closed active instance %s", name)
	default:
	}
	m.release(a)
	require.Equal(t, "a", receive(t, closed))
	again := get("a")
	m.release(again)
	require.EqualValues(t, 5, made.Load())
	require.NoError(t, m.Close())
	require.Len(t, closed, 3) // c, d and the second a, exactly once each.
	require.NoError(t, m.Close())
	_, err := m.acquire(t.Context(), instanceParent("a"))
	require.Equal(t, codes.Unavailable, status.Code(err))
}

func receive[T any](t *testing.T, ch <-chan T) T {
	t.Helper()
	select {
	case value := <-ch:
		return value
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for instance operation")
	}
	var zero T
	return zero
}

func waitForRefs(t *testing.T, m *InstanceManager, parent *pluginproto.ResourceObject, refs int) {
	t.Helper()
	key, err := parentKey(parent)
	require.NoError(t, err)
	require.Eventually(t, func() bool {
		m.mu.Lock()
		defer m.mu.Unlock()
		return m.entries[key] != nil && m.entries[key].refs == refs
	}, 5*time.Second, time.Millisecond)
}

func TestInstanceConcurrentConstructionAndCallerCancellation(t *testing.T) {
	entered, proceed := make(chan struct{}), make(chan struct{})
	var made atomic.Int32
	m := instanceManager(t, 1, func(ctx context.Context, _ *pluginproto.ResourceObject) (ResourceHandlers, error) {
		made.Add(1)
		close(entered)
		select {
		case <-proceed:
			return ResourceHandlers{}, nil
		case <-ctx.Done():
			return ResourceHandlers{}, ctx.Err()
		}
	})
	parent := instanceParent("a")
	ctx, cancel := context.WithCancel(t.Context())
	first := make(chan error, 1)
	go func() { _, err := m.acquire(ctx, parent); first <- err }()
	receive(t, entered)
	const count = 10
	results := make(chan *instanceEntry, count)
	errs := make(chan error, count)
	for range count {
		go func() { e, err := m.acquire(t.Context(), parent); results <- e; errs <- err }()
	}
	waitForRefs(t, m, parent, count+1)
	cancel()
	require.Equal(t, codes.Canceled, status.Code(receive(t, first)))
	close(proceed)
	var previous *instanceEntry
	for range count {
		entry := receive(t, results)
		require.NoError(t, receive(t, errs))
		require.NotNil(t, entry)
		if previous != nil {
			require.Same(t, previous, entry)
		}
		previous = entry
		m.release(entry)
	}
	require.EqualValues(t, 1, made.Load())
}

func TestInstanceCanceledConstructionRetriesAfterExit(t *testing.T) {
	canceled, finish := make(chan struct{}), make(chan struct{})
	var made atomic.Int32
	m := instanceManager(t, 1, func(ctx context.Context, _ *pluginproto.ResourceObject) (ResourceHandlers, error) {
		if made.Add(1) == 1 {
			<-ctx.Done()
			close(canceled)
			<-finish
			return ResourceHandlers{}, ctx.Err()
		}
		return ResourceHandlers{}, nil
	})
	parent := instanceParent("a")
	ctx, cancel := context.WithCancel(t.Context())
	result := make(chan error, 1)
	go func() { _, err := m.acquire(ctx, parent); result <- err }()
	waitForRefs(t, m, parent, 1)
	cancel()
	require.Equal(t, codes.Canceled, status.Code(receive(t, result)))
	receive(t, canceled)
	next := make(chan *instanceEntry, 1)
	go func() { entry, err := m.acquire(t.Context(), parent); result <- err; next <- entry }()
	require.EqualValues(t, 1, made.Load())
	close(finish)
	require.NoError(t, receive(t, result))
	m.release(receive(t, next))
	require.EqualValues(t, 2, made.Load())
}

func TestInstanceFactoryFailures(t *testing.T) {
	for _, fail := range []string{"error", "panic"} {
		t.Run(fail, func(t *testing.T) {
			var made, cleaned atomic.Int32
			want := errors.New("failed to connect")
			m := instanceManager(t, 1, func(context.Context, *pluginproto.ResourceObject) (ResourceHandlers, error) {
				if made.Add(1) > 1 {
					return ResourceHandlers{}, nil
				}
				instance := ResourceHandlers{Close: func() error { cleaned.Add(1); return nil }}
				switch fail {
				case "panic":
					panic("factory failure")
				default:
					return instance, want
				}
			})
			_, err := m.acquire(t.Context(), instanceParent("a"))
			require.Error(t, err)
			if fail == "error" {
				require.ErrorIs(t, err, want)
			}
			e, err := m.acquire(t.Context(), instanceParent("a"))
			require.NoError(t, err)
			m.release(e)
			require.NoError(t, m.Close())
			if fail != "panic" {
				require.EqualValues(t, 1, cleaned.Load())
			}
		})
	}
}

func TestInstanceCloseCancelsFactoryAndWaitsForLeases(t *testing.T) {
	canceled := make(chan struct{})
	closed := make(chan string, 2)
	m, err := NewInstanceManager(Handlers{}, func(ctx context.Context, parent *pluginproto.ResourceObject) (ResourceHandlers, error) {
		if parent.GetName() == "building" {
			<-ctx.Done()
			close(canceled)
		}
		return ResourceHandlers{Close: func() error { closed <- parent.GetName(); return nil }}, nil
	})
	require.NoError(t, err)
	active, err := m.acquire(t.Context(), instanceParent("active"))
	require.NoError(t, err)
	building := make(chan error, 1)
	go func() { _, err := m.acquire(t.Context(), instanceParent("building")); building <- err }()
	waitForRefs(t, m, instanceParent("building"), 1)
	done := make(chan error, 2)
	go func() { done <- m.Close() }()
	go func() { done <- m.Close() }()
	receive(t, canceled)
	require.Equal(t, codes.Unavailable, status.Code(receive(t, building)))
	require.Equal(t, "building", receive(t, closed))
	select {
	case <-done:
		t.Fatal("Close returned while an instance was in use")
	default:
	}
	m.release(active)
	require.NoError(t, receive(t, done))
	require.NoError(t, receive(t, done))
	require.Equal(t, "active", receive(t, closed))
}

func TestInstanceCloseErrors(t *testing.T) {
	want := errors.New("cleanup failed")
	m, err := NewInstanceManager(Handlers{}, func(context.Context, *pluginproto.ResourceObject) (ResourceHandlers, error) {
		return ResourceHandlers{Close: func() error { return want }}, nil
	})
	require.NoError(t, err)
	entry, err := m.acquire(t.Context(), instanceParent("a"))
	require.NoError(t, err)
	m.release(entry)
	require.ErrorIs(t, m.Close(), want)
	require.ErrorIs(t, m.Close(), want)
}

type instanceStream[T any] struct {
	grpc.ServerStream
	ctx  context.Context
	send func(*T) error
}

func (s instanceStream[T]) Context() context.Context { return s.ctx }
func (s instanceStream[T]) Send(value *T) error {
	if s.send != nil {
		return s.send(value)
	}
	return nil
}

type instanceServices struct {
	pluginproto.UnimplementedDataServiceServer
	pluginproto.UnimplementedRouteServiceServer
	data  func(*pluginproto.QueryChunkedDataRequest, grpc.ServerStreamingServer[pluginproto.QueryChunkedDataResponse]) error
	route func(*pluginproto.CallRouteRequest, grpc.ServerStreamingServer[pluginproto.CallRouteResponse]) error
}

func (h *instanceServices) QueryChunkedData(req *pluginproto.QueryChunkedDataRequest, stream grpc.ServerStreamingServer[pluginproto.QueryChunkedDataResponse]) error {
	return h.data(req, stream)
}
func (h *instanceServices) CallRoute(req *pluginproto.CallRouteRequest, stream grpc.ServerStreamingServer[pluginproto.CallRouteResponse]) error {
	return h.route(req, stream)
}

func TestInstanceHandlerDispatchAndRouteScope(t *testing.T) {
	var made atomic.Int32
	type callerKey struct{}
	m := instanceManager(t, 2, func(_ context.Context, parent *pluginproto.ResourceObject) (ResourceHandlers, error) {
		made.Add(1)
		service := &instanceServices{
			data: func(req *pluginproto.QueryChunkedDataRequest, stream grpc.ServerStreamingServer[pluginproto.QueryChunkedDataResponse]) error {
				return stream.Send(pluginproto.QueryChunkedDataResponse_builder{RefId: new(req.GetQueries()[0].GetRefId())}.Build())
			},
			route: func(_ *pluginproto.CallRouteRequest, stream grpc.ServerStreamingServer[pluginproto.CallRouteResponse]) error {
				return stream.Send(pluginproto.CallRouteResponse_builder{Body: []byte(parent.GetNamespace())}.Build())
			},
		}
		health := HealthCheckFunc(func(ctx context.Context, _ *pluginproto.CheckHealthRequest) (*pluginproto.CheckHealthResponse, error) {
			return pluginproto.CheckHealthResponse_builder{Message: new(fmt.Sprint(ctx.Value(callerKey{})))}.Build(), nil
		})
		return ResourceHandlers{DataQuery: service, RouteHandler: service, Health: health}, nil
	})
	parent := instanceParent("a")
	for _, caller := range []string{"alice", "bob"} {
		res, err := m.Health().CheckHealth(context.WithValue(t.Context(), callerKey{}, caller), pluginproto.CheckHealthRequest_builder{Resource: parent}.Build())
		require.NoError(t, err)
		require.Equal(t, caller, res.GetMessage())
	}
	var ref string
	err := m.DataQuery().QueryChunkedData(pluginproto.QueryChunkedDataRequest_builder{Resource: parent, Queries: []*pluginproto.DataQuery{pluginproto.DataQuery_builder{RefId: new("A")}.Build()}}.Build(), instanceStream[pluginproto.QueryChunkedDataResponse]{ctx: t.Context(), send: func(res *pluginproto.QueryChunkedDataResponse) error { ref = res.GetRefId(); return nil }})
	require.NoError(t, err)
	require.Equal(t, "A", ref)
	routeParent := proto.Clone(parent).(*pluginproto.ResourceObject)
	req := pluginproto.CallRouteRequest_builder{Resource: routeParent, Group: new(parent.GetGroup()), Version: new(parent.GetVersion()), Namespace: new(parent.GetNamespace())}.Build()
	var body string
	stream := instanceStream[pluginproto.CallRouteResponse]{ctx: t.Context(), send: func(res *pluginproto.CallRouteResponse) error { body = string(res.GetBody()); return nil }}
	require.NoError(t, m.RouteHandler().CallRoute(req, stream))
	require.Equal(t, "tenant-a", body)
	require.EqualValues(t, 1, made.Load())
	require.Equal(t, "tenant-a", routeParent.GetNamespace())
	req.SetNamespace("tenant-b")
	routeParent.SetNamespace("tenant-b")
	require.NoError(t, m.RouteHandler().CallRoute(req, stream))
	require.Equal(t, "tenant-b", body)
	require.EqualValues(t, 2, made.Load())
	routeParent.SetNamespace("tenant-a")
	require.Equal(t, codes.InvalidArgument, status.Code(m.RouteHandler().CallRoute(req, stream)))
}

func TestInstanceStreamKeepsLeaseUntilReturn(t *testing.T) {
	for _, kind := range []string{"data", "route"} {
		t.Run(kind, func(t *testing.T) {
			entered, finish, closed := make(chan struct{}), make(chan struct{}), make(chan string, 2)
			service := &instanceServices{
				data: func(_ *pluginproto.QueryChunkedDataRequest, stream grpc.ServerStreamingServer[pluginproto.QueryChunkedDataResponse]) error {
					close(entered)
					<-finish
					return stream.Send(&pluginproto.QueryChunkedDataResponse{})
				},
				route: func(_ *pluginproto.CallRouteRequest, stream grpc.ServerStreamingServer[pluginproto.CallRouteResponse]) error {
					close(entered)
					<-finish
					return stream.Send(&pluginproto.CallRouteResponse{})
				},
			}
			m := instanceManager(t, 1, func(_ context.Context, parent *pluginproto.ResourceObject) (ResourceHandlers, error) {
				return ResourceHandlers{DataQuery: service, RouteHandler: service, Close: func() error { closed <- parent.GetName(); return nil }}, nil
			})
			result := make(chan error, 1)
			sendErr := errors.New("stream closed")
			go func() {
				if kind == "data" {
					result <- m.DataQuery().QueryChunkedData(pluginproto.QueryChunkedDataRequest_builder{Resource: instanceParent("a")}.Build(), instanceStream[pluginproto.QueryChunkedDataResponse]{ctx: t.Context(), send: func(*pluginproto.QueryChunkedDataResponse) error { return sendErr }})
				} else {
					result <- m.RouteHandler().CallRoute(pluginproto.CallRouteRequest_builder{Resource: instanceParent("a"), Namespace: new("tenant-a")}.Build(), instanceStream[pluginproto.CallRouteResponse]{ctx: t.Context(), send: func(*pluginproto.CallRouteResponse) error { return sendErr }})
				}
			}()
			receive(t, entered)
			b, err := m.acquire(t.Context(), instanceParent("b"))
			require.NoError(t, err)
			m.release(b)
			select {
			case <-closed:
				t.Fatal("closed an instance during its stream")
			default:
			}
			close(finish)
			require.ErrorIs(t, receive(t, result), sendErr)
			require.Equal(t, "a", receive(t, closed))
		})
	}
}

func TestInstanceMissingService(t *testing.T) {
	m := instanceManager(t, 1, func(context.Context, *pluginproto.ResourceObject) (ResourceHandlers, error) {
		return ResourceHandlers{}, nil
	})
	parent := instanceParent("a")
	_, err := m.Health().CheckHealth(t.Context(), pluginproto.CheckHealthRequest_builder{Resource: parent}.Build())
	require.Equal(t, codes.Unimplemented, status.Code(err))
	require.Equal(t, codes.Unimplemented, status.Code(m.DataQuery().QueryChunkedData(pluginproto.QueryChunkedDataRequest_builder{Resource: parent}.Build(), instanceStream[pluginproto.QueryChunkedDataResponse]{ctx: t.Context()})))
	require.Equal(t, codes.Unimplemented, status.Code(m.RouteHandler().CallRoute(pluginproto.CallRouteRequest_builder{Resource: parent, Namespace: new("tenant-a")}.Build(), instanceStream[pluginproto.CallRouteResponse]{ctx: t.Context()})))
}

func TestInstanceConcurrentEviction(t *testing.T) {
	var made, cleaned atomic.Int32
	m := instanceManager(t, 2, func(context.Context, *pluginproto.ResourceObject) (ResourceHandlers, error) {
		made.Add(1)
		return ResourceHandlers{Close: func() error { cleaned.Add(1); return nil }}, nil
	})
	var workers sync.WaitGroup
	errs := make(chan error, 100)
	for i := range 100 {
		workers.Go(func() {
			entry, err := m.acquire(t.Context(), instanceParent(fmt.Sprint(i%5)))
			if err == nil {
				m.release(entry)
			}
			errs <- err
		})
	}
	workers.Wait()
	close(errs)
	for err := range errs {
		require.NoError(t, err)
	}
	require.NoError(t, m.Close())
	require.Equal(t, made.Load(), cleaned.Load())
}

func TestManagedHealthLeavesProcessHealthDirect(t *testing.T) {
	var made atomic.Int32
	m := instanceManager(t, 1, func(context.Context, *pluginproto.ResourceObject) (ResourceHandlers, error) {
		made.Add(1)
		return ResourceHandlers{}, nil
	})
	unhealthy := errors.New("runner stopped")
	diagnostics := grpcplugin.NewDiagnosticsHandler(m.Health().CheckHealth, func(context.Context) error { return unhealthy })
	result, err := diagnostics.CheckHealth(t.Context(), &pluginproto.CheckHealthRequest{})
	require.NoError(t, err)
	require.Equal(t, pluginproto.CheckHealthResponse_HEALTH_STATUS_ERROR, result.GetStatus())
	require.Equal(t, unhealthy.Error(), result.GetMessage())
	require.Zero(t, made.Load())
}

func TestInstanceCleanupPanic(t *testing.T) {
	m, err := NewInstanceManager(Handlers{}, func(context.Context, *pluginproto.ResourceObject) (ResourceHandlers, error) {
		return ResourceHandlers{Close: func() error { panic("cleanup failure") }}, nil
	})
	require.NoError(t, err)
	entry, err := m.acquire(t.Context(), instanceParent("a"))
	require.NoError(t, err)
	m.release(entry)
	require.ErrorContains(t, m.Close(), "instance cleanup panicked")
}

func TestInstanceDirectComposition(t *testing.T) {
	var made atomic.Int32
	directErr := errors.New("direct handler")
	factoryErr := errors.New("factory failed")
	service := &instanceServices{
		data: func(*pluginproto.QueryChunkedDataRequest, grpc.ServerStreamingServer[pluginproto.QueryChunkedDataResponse]) error {
			return directErr
		},
		route: func(*pluginproto.CallRouteRequest, grpc.ServerStreamingServer[pluginproto.CallRouteResponse]) error {
			return directErr
		},
	}
	direct := Handlers{
		Admission:    &pluginproto.UnimplementedAdmissionServiceServer{},
		Conversion:   &pluginproto.UnimplementedConversionServiceServer{},
		RouteHandler: service,
		Health: HealthCheckFunc(func(context.Context, *pluginproto.CheckHealthRequest) (*pluginproto.CheckHealthResponse, error) {
			return nil, directErr
		}),
	}
	m, err := NewInstanceManager(direct, func(_ context.Context, parent *pluginproto.ResourceObject) (ResourceHandlers, error) {
		made.Add(1)
		if parent.GetName() == "failed" {
			return ResourceHandlers{}, factoryErr
		}
		return ResourceHandlers{}, nil
	}, WithInstanceCapacity(1))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, m.Close()) })
	config, err := m.Config(ManagedRoutes)
	require.NoError(t, err)
	h := config.Handlers
	require.Same(t, direct.Admission, h.Admission)
	require.Same(t, direct.Conversion, h.Conversion)
	require.Nil(t, h.DataQuery)
	directConfig, err := m.Config()
	require.NoError(t, err)
	require.Same(t, service, directConfig.Handlers.RouteHandler)
	_, err = h.Health.CheckHealth(t.Context(), pluginproto.CheckHealthRequest_builder{Resource: instanceParent("settings")}.Build())
	require.ErrorIs(t, err, directErr)
	stream := instanceStream[pluginproto.CallRouteResponse]{ctx: t.Context()}
	require.ErrorIs(t, h.RouteHandler.CallRoute(&pluginproto.CallRouteRequest{}, stream), directErr)
	require.Zero(t, made.Load())
	parent := instanceParent("a")
	req := pluginproto.CallRouteRequest_builder{Resource: parent, Namespace: new(parent.GetNamespace())}.Build()
	require.ErrorIs(t, h.RouteHandler.CallRoute(req, stream), directErr)
	require.EqualValues(t, 1, made.Load())
	req.SetResource(instanceParent("failed"))
	require.ErrorIs(t, h.RouteHandler.CallRoute(req, stream), factoryErr)

	// Selected data and health services also use their direct fallback.
	m.direct.DataQuery = service
	config, err = m.Config(ManagedData, ManagedHealth)
	require.NoError(t, err)
	h = config.Handlers
	for _, resource := range []*pluginproto.ResourceObject{nil, parent} {
		err := h.DataQuery.QueryChunkedData(pluginproto.QueryChunkedDataRequest_builder{Resource: resource}.Build(), instanceStream[pluginproto.QueryChunkedDataResponse]{ctx: t.Context()})
		require.ErrorIs(t, err, directErr)
		_, err = h.Health.CheckHealth(t.Context(), pluginproto.CheckHealthRequest_builder{Resource: resource}.Build())
		require.ErrorIs(t, err, directErr)
	}
}

func TestInstanceOptions(t *testing.T) {
	factory := func(context.Context, *pluginproto.ResourceObject) (ResourceHandlers, error) {
		return ResourceHandlers{}, nil
	}
	for _, options := range [][]InstanceOption{{nil}, {WithInstanceCapacity(-1)}, {WithInstanceTTL(-time.Second)}} {
		_, err := NewInstanceManager(Handlers{}, factory, options...)
		require.Error(t, err)
	}
	for _, tc := range []struct {
		options  []InstanceOption
		capacity int
		ttl      time.Duration
	}{
		{nil, 128, 0},
		{[]InstanceOption{WithInstanceCapacity(5), WithInstanceTTL(time.Minute)}, 5, time.Minute},
		{[]InstanceOption{WithInstanceCapacity(5), WithInstanceCapacity(0), WithInstanceTTL(time.Minute), WithInstanceTTL(0)}, 128, 0},
	} {
		m, err := NewInstanceManager(Handlers{}, factory, tc.options...)
		require.NoError(t, err)
		require.Equal(t, tc.capacity, m.capacity)
		require.Equal(t, tc.ttl, m.ttl)
		require.NoError(t, m.Close())
	}
}

func TestInstanceTTL(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var made, closed atomic.Int32
		m, err := NewInstanceManager(Handlers{}, func(context.Context, *pluginproto.ResourceObject) (ResourceHandlers, error) {
			made.Add(1)
			time.Sleep(time.Minute) // Construction time does not count toward TTL.
			return ResourceHandlers{Close: func() error { closed.Add(1); return nil }}, nil
		}, WithInstanceTTL(time.Minute))
		require.NoError(t, err)
		first, err := m.acquire(t.Context(), instanceParent("a"))
		require.NoError(t, err)
		time.Sleep(30 * time.Second)
		again, err := m.acquire(t.Context(), instanceParent("a"))
		require.NoError(t, err)
		require.Same(t, first, again)
		m.release(again)
		time.Sleep(30 * time.Second)
		synctest.Wait()
		// Access did not extend the TTL, and expiration preserves the active lease.
		m.mu.Lock()
		require.Empty(t, m.entries)
		m.mu.Unlock()
		require.Zero(t, closed.Load())
		second, err := m.acquire(t.Context(), instanceParent("a"))
		require.NoError(t, err)
		require.NotSame(t, first, second)
		require.EqualValues(t, 2, made.Load())
		m.release(first)
		synctest.Wait()
		require.EqualValues(t, 1, closed.Load())
		m.release(second)
		time.Sleep(time.Minute)
		synctest.Wait()
		require.EqualValues(t, 2, closed.Load()) // Idle instances expire without requests.
		require.NoError(t, m.Close())
		time.Sleep(time.Hour)
		synctest.Wait()
		require.EqualValues(t, 2, closed.Load())
	})
}

func TestInstanceTTLTimerCancellation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var closed atomic.Int32
		m, err := NewInstanceManager(Handlers{}, func(context.Context, *pluginproto.ResourceObject) (ResourceHandlers, error) {
			return ResourceHandlers{Close: func() error { closed.Add(1); return nil }}, nil
		}, WithInstanceCapacity(1), WithInstanceTTL(time.Minute))
		require.NoError(t, err)
		first, err := m.acquire(t.Context(), instanceParent("a"))
		require.NoError(t, err)
		m.release(first)
		second, err := m.acquire(t.Context(), instanceParent("b"))
		require.NoError(t, err)
		m.release(second)
		synctest.Wait()
		require.EqualValues(t, 1, closed.Load())
		require.Nil(t, first.timer)
		require.NoError(t, m.Close())
		require.Nil(t, second.timer)
		time.Sleep(time.Hour)
		synctest.Wait()
		require.EqualValues(t, 2, closed.Load())
	})
}

func TestInstanceRouteParentValidation(t *testing.T) {
	for _, tc := range []struct {
		name                                      string
		group, version, namespace, routeNamespace string
		valid                                     bool
	}{
		{"missing group", "", "v1", "tenant-a", "tenant-a", false},
		{"missing version", "example.grafana.app", "", "tenant-a", "tenant-a", false},
		{"missing namespace", "example.grafana.app", "v1", "", "tenant-a", false},
		{"different namespace", "example.grafana.app", "v1", "tenant-b", "tenant-a", false},
		{"namespaced parent on cluster route", "example.grafana.app", "v1", "tenant-a", "", false},
		{"different group", "other.grafana.app", "v1", "tenant-a", "tenant-a", false},
		{"cluster parent", "example.grafana.app", "v1", "", "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var made atomic.Int32
			m := instanceManager(t, 1, func(context.Context, *pluginproto.ResourceObject) (ResourceHandlers, error) {
				made.Add(1)
				return ResourceHandlers{}, nil
			})
			parent := instanceParent("a")
			parent.SetGroup(tc.group)
			parent.SetVersion(tc.version)
			parent.SetNamespace(tc.namespace)
			original := proto.Clone(parent)
			req := pluginproto.CallRouteRequest_builder{
				Resource: parent, Group: new("example.grafana.app"), Version: new("v1"), Namespace: new(tc.routeNamespace),
			}.Build()
			err := m.RouteHandler().CallRoute(req, instanceStream[pluginproto.CallRouteResponse]{ctx: t.Context()})
			if tc.valid {
				require.Equal(t, codes.Unimplemented, status.Code(err))
				require.EqualValues(t, 1, made.Load())
			} else {
				require.Equal(t, codes.InvalidArgument, status.Code(err))
				require.Zero(t, made.Load())
			}
			require.True(t, proto.Equal(original, parent))
		})
	}
}

func TestInstanceConfigOwnsCleanupAndValidatesServices(t *testing.T) {
	var closed atomic.Int32
	m := instanceManager(t, 1, func(context.Context, *pluginproto.ResourceObject) (ResourceHandlers, error) {
		return ResourceHandlers{Close: func() error { closed.Add(1); return nil }}, nil
	})
	entry, err := m.acquire(t.Context(), instanceParent("a"))
	require.NoError(t, err)
	m.release(entry)
	config, err := m.Config(ManagedRoutes, ManagedService(999))
	require.ErrorContains(t, err, "unknown managed service")
	require.Nil(t, config.Handlers.RouteHandler)
	require.NotNil(t, config.Close)
	require.NoError(t, config.Close())
	require.EqualValues(t, 1, closed.Load())
}
