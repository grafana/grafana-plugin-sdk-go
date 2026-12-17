package plugin

import (
	"context"

	"errors"
	"fmt"
	"k8s.io/apimachinery/pkg/runtime/schema"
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

func runtimeParent(name string) *pluginproto.ResourceObject {
	return pluginproto.ResourceObject_builder{
		Namespace: new("tenant-a"), Group: new("example.grafana.app"), Version: new("v1"),
		Resource: new("settings"), Name: new(name), Rv: new("1"), Raw: []byte(`{"spec":{}}`),
	}.Build()
}

func testResourceRuntime(t *testing.T, capacity int, factory ResourceRuntimeFactory) *resourceRuntimeManager {
	t.Helper()
	m, err := newResourceRuntimeManager(Handlers{}, schema.GroupResource{Group: "example.grafana.app", Resource: "settings"}, factory, WithResourceRuntimeCapacity(capacity))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, m.close()) })
	return m
}

func TestResourceRuntimeConfig(t *testing.T) {
	_, err := newResourceRuntimeManager(Handlers{}, schema.GroupResource{Group: "example.grafana.app", Resource: "settings"}, nil)
	require.ErrorContains(t, err, "factory")
	_, err = newResourceRuntimeManager(Handlers{}, schema.GroupResource{Group: "example.grafana.app", Resource: "settings"}, func(context.Context, *pluginproto.ResourceObject) (ResourceRuntime, error) {
		return ResourceRuntime{}, nil
	}, WithResourceRuntimeCapacity(-1))
	require.ErrorContains(t, err, "capacity")
	m := testResourceRuntime(t, 0, func(context.Context, *pluginproto.ResourceObject) (ResourceRuntime, error) {
		return ResourceRuntime{}, nil
	})
	require.Equal(t, 128, m.capacity)
}

func TestResourceRuntimeKeyAndParentCopy(t *testing.T) {
	var made atomic.Int32
	m := testResourceRuntime(t, 20, func(_ context.Context, parent *pluginproto.ResourceObject) (ResourceRuntime, error) {
		made.Add(1)
		parent.SetRaw([]byte(`{"changed":true}`))
		parent.SetName("changed")
		parent.GetDecryptedSecureValues()["password"] = "changed"
		return ResourceRuntime{}, nil
	})
	parent := runtimeParent("a")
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
			obj := runtimeParent("a")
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

func TestResourceRuntimeLRUAndLeases(t *testing.T) {
	closed := make(chan string, 10)
	var made atomic.Int32
	m := testResourceRuntime(t, 2, func(_ context.Context, parent *pluginproto.ResourceObject) (ResourceRuntime, error) {
		made.Add(1)
		return ResourceRuntime{Close: func() error { closed <- parent.GetName(); return nil }}, nil
	})
	get := func(name string) *runtimeEntry {
		t.Helper()
		entry, err := m.acquire(t.Context(), runtimeParent(name))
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
		t.Fatalf("closed active runtime entry %s", name)
	default:
	}
	m.release(a)
	require.Equal(t, "a", receive(t, closed))
	again := get("a")
	m.release(again)
	require.EqualValues(t, 5, made.Load())
	require.NoError(t, m.close())
	require.Len(t, closed, 3) // c, d and the second a, exactly once each.
	require.NoError(t, m.close())
	_, err := m.acquire(t.Context(), runtimeParent("a"))
	require.Equal(t, codes.Unavailable, status.Code(err))
}

func receive[T any](t *testing.T, ch <-chan T) T {
	t.Helper()
	select {
	case value := <-ch:
		return value
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for runtime operation")
	}
	var zero T
	return zero
}

func waitForRefs(t *testing.T, m *resourceRuntimeManager, parent *pluginproto.ResourceObject, refs int) {
	t.Helper()
	key, err := parentKey(parent)
	require.NoError(t, err)
	require.Eventually(t, func() bool {
		m.mu.Lock()
		defer m.mu.Unlock()
		return m.entries[key] != nil && m.entries[key].refs == refs
	}, 5*time.Second, time.Millisecond)
}

func TestResourceRuntimeConcurrentConstructionAndCallerCancellation(t *testing.T) {
	entered, proceed := make(chan struct{}), make(chan struct{})
	var made atomic.Int32
	m := testResourceRuntime(t, 1, func(ctx context.Context, _ *pluginproto.ResourceObject) (ResourceRuntime, error) {
		made.Add(1)
		close(entered)
		select {
		case <-proceed:
			return ResourceRuntime{}, nil
		case <-ctx.Done():
			return ResourceRuntime{}, ctx.Err()
		}
	})
	parent := runtimeParent("a")
	ctx, cancel := context.WithCancel(t.Context())
	first := make(chan error, 1)
	go func() { _, err := m.acquire(ctx, parent); first <- err }()
	receive(t, entered)
	const count = 10
	results := make(chan *runtimeEntry, count)
	errs := make(chan error, count)
	for range count {
		go func() { e, err := m.acquire(t.Context(), parent); results <- e; errs <- err }()
	}
	waitForRefs(t, m, parent, count+1)
	cancel()
	require.Equal(t, codes.Canceled, status.Code(receive(t, first)))
	close(proceed)
	var previous *runtimeEntry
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

func TestResourceRuntimeCanceledConstructionRetriesAfterExit(t *testing.T) {
	canceled, finish := make(chan struct{}), make(chan struct{})
	var made atomic.Int32
	m := testResourceRuntime(t, 1, func(ctx context.Context, _ *pluginproto.ResourceObject) (ResourceRuntime, error) {
		if made.Add(1) == 1 {
			<-ctx.Done()
			close(canceled)
			<-finish
			return ResourceRuntime{}, ctx.Err()
		}
		return ResourceRuntime{}, nil
	})
	parent := runtimeParent("a")
	ctx, cancel := context.WithCancel(t.Context())
	result := make(chan error, 1)
	go func() { _, err := m.acquire(ctx, parent); result <- err }()
	waitForRefs(t, m, parent, 1)
	cancel()
	require.Equal(t, codes.Canceled, status.Code(receive(t, result)))
	receive(t, canceled)
	next := make(chan *runtimeEntry, 1)
	go func() { entry, err := m.acquire(t.Context(), parent); result <- err; next <- entry }()
	require.EqualValues(t, 1, made.Load())
	close(finish)
	require.NoError(t, receive(t, result))
	m.release(receive(t, next))
	require.EqualValues(t, 2, made.Load())
}

func TestResourceRuntimeFactoryFailures(t *testing.T) {
	for _, fail := range []string{"error", "panic"} {
		t.Run(fail, func(t *testing.T) {
			var made, cleaned atomic.Int32
			want := errors.New("failed to connect")
			m := testResourceRuntime(t, 1, func(context.Context, *pluginproto.ResourceObject) (ResourceRuntime, error) {
				if made.Add(1) > 1 {
					return ResourceRuntime{}, nil
				}
				handlers := ResourceRuntime{Close: func() error { cleaned.Add(1); return nil }}
				switch fail {
				case "panic":
					panic("factory failure")
				default:
					return handlers, want
				}
			})
			_, err := m.acquire(t.Context(), runtimeParent("a"))
			require.Error(t, err)
			if fail == "error" {
				require.ErrorIs(t, err, want)
			}
			e, err := m.acquire(t.Context(), runtimeParent("a"))
			require.NoError(t, err)
			m.release(e)
			require.NoError(t, m.close())
			if fail != "panic" {
				require.EqualValues(t, 1, cleaned.Load())
			}
		})
	}
}

func TestResourceRuntimeCloseCancelsFactoryAndWaitsForLeases(t *testing.T) {
	canceled := make(chan struct{})
	closed := make(chan string, 2)
	m, err := newResourceRuntimeManager(Handlers{}, schema.GroupResource{Group: "example.grafana.app", Resource: "settings"}, func(ctx context.Context, parent *pluginproto.ResourceObject) (ResourceRuntime, error) {
		if parent.GetName() == "building" {
			<-ctx.Done()
			close(canceled)
		}
		return ResourceRuntime{Close: func() error { closed <- parent.GetName(); return nil }}, nil
	})
	require.NoError(t, err)
	active, err := m.acquire(t.Context(), runtimeParent("active"))
	require.NoError(t, err)
	building := make(chan error, 1)
	go func() { _, err := m.acquire(t.Context(), runtimeParent("building")); building <- err }()
	waitForRefs(t, m, runtimeParent("building"), 1)
	done := make(chan error, 2)
	go func() { done <- m.close() }()
	go func() { done <- m.close() }()
	receive(t, canceled)
	require.Equal(t, codes.Unavailable, status.Code(receive(t, building)))
	require.Equal(t, "building", receive(t, closed))
	select {
	case <-done:
		t.Fatal("Close returned while a runtime entry was in use")
	default:
	}
	m.release(active)
	require.NoError(t, receive(t, done))
	require.NoError(t, receive(t, done))
	require.Equal(t, "active", receive(t, closed))
}

func TestResourceRuntimeCloseErrors(t *testing.T) {
	want := errors.New("cleanup failed")
	m, err := newResourceRuntimeManager(Handlers{}, schema.GroupResource{Group: "example.grafana.app", Resource: "settings"}, func(context.Context, *pluginproto.ResourceObject) (ResourceRuntime, error) {
		return ResourceRuntime{Close: func() error { return want }}, nil
	})
	require.NoError(t, err)
	entry, err := m.acquire(t.Context(), runtimeParent("a"))
	require.NoError(t, err)
	m.release(entry)
	require.ErrorIs(t, m.close(), want)
	require.ErrorIs(t, m.close(), want)
}

type runtimeStream[T any] struct {
	grpc.ServerStream
	ctx  context.Context
	send func(*T) error
}

func (s runtimeStream[T]) Context() context.Context { return s.ctx }
func (s runtimeStream[T]) Send(value *T) error {
	if s.send != nil {
		return s.send(value)
	}
	return nil
}

type runtimeServices struct {
	pluginproto.UnimplementedDataServiceServer
	pluginproto.UnimplementedRouteServiceServer
	data  func(*pluginproto.QueryChunkedDataRequest, grpc.ServerStreamingServer[pluginproto.QueryChunkedDataResponse]) error
	route func(*pluginproto.CallRouteRequest, grpc.ServerStreamingServer[pluginproto.CallRouteResponse]) error
}

func (h *runtimeServices) QueryChunkedData(req *pluginproto.QueryChunkedDataRequest, stream grpc.ServerStreamingServer[pluginproto.QueryChunkedDataResponse]) error {
	return h.data(req, stream)
}
func (h *runtimeServices) CallRoute(req *pluginproto.CallRouteRequest, stream grpc.ServerStreamingServer[pluginproto.CallRouteResponse]) error {
	return h.route(req, stream)
}

func TestResourceRuntimeHandlerDispatchAndRouteScope(t *testing.T) {
	var made atomic.Int32
	type callerKey struct{}
	m := testResourceRuntime(t, 2, func(_ context.Context, parent *pluginproto.ResourceObject) (ResourceRuntime, error) {
		made.Add(1)
		service := &runtimeServices{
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
		return ResourceRuntime{DataQuery: service, RouteHandler: service, Health: health}, nil
	})
	parent := runtimeParent("a")
	for _, caller := range []string{"alice", "bob"} {
		res, err := m.health().CheckHealth(context.WithValue(t.Context(), callerKey{}, caller), pluginproto.CheckHealthRequest_builder{Resource: parent}.Build())
		require.NoError(t, err)
		require.Equal(t, caller, res.GetMessage())
	}
	var ref string
	err := m.dataQuery().QueryChunkedData(pluginproto.QueryChunkedDataRequest_builder{Resource: parent, Queries: []*pluginproto.DataQuery{pluginproto.DataQuery_builder{RefId: new("A")}.Build()}}.Build(), runtimeStream[pluginproto.QueryChunkedDataResponse]{ctx: t.Context(), send: func(res *pluginproto.QueryChunkedDataResponse) error { ref = res.GetRefId(); return nil }})
	require.NoError(t, err)
	require.Equal(t, "A", ref)
	routeParent := proto.Clone(parent).(*pluginproto.ResourceObject)
	req := pluginproto.CallRouteRequest_builder{Resource: routeParent, Group: new(parent.GetGroup()), Version: new(parent.GetVersion()), Namespace: new(parent.GetNamespace())}.Build()
	var body string
	stream := runtimeStream[pluginproto.CallRouteResponse]{ctx: t.Context(), send: func(res *pluginproto.CallRouteResponse) error { body = string(res.GetBody()); return nil }}
	require.NoError(t, m.routeHandler().CallRoute(req, stream))
	require.Equal(t, "tenant-a", body)
	require.EqualValues(t, 1, made.Load())
	require.Equal(t, "tenant-a", routeParent.GetNamespace())
	req.SetNamespace("tenant-b")
	routeParent.SetNamespace("tenant-b")
	require.NoError(t, m.routeHandler().CallRoute(req, stream))
	require.Equal(t, "tenant-b", body)
	require.EqualValues(t, 2, made.Load())
	routeParent.SetNamespace("tenant-a")
	require.Equal(t, codes.InvalidArgument, status.Code(m.routeHandler().CallRoute(req, stream)))
}

func TestResourceRuntimeStreamKeepsLeaseUntilReturn(t *testing.T) {
	for _, kind := range []string{"data", "route"} {
		for _, replacement := range []string{"capacity", "revision"} {
			t.Run(kind+"/"+replacement, func(t *testing.T) {
				entered, finish, closed := make(chan struct{}), make(chan struct{}), make(chan string, 2)
				service := &runtimeServices{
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
				m := testResourceRuntime(t, 1, func(_ context.Context, parent *pluginproto.ResourceObject) (ResourceRuntime, error) {
					return ResourceRuntime{DataQuery: service, RouteHandler: service, Close: func() error { closed <- parent.GetName(); return nil }}, nil
				})
				result := make(chan error, 1)
				sendErr := errors.New("stream closed")
				go func() {
					if kind == "data" {
						result <- m.dataQuery().QueryChunkedData(pluginproto.QueryChunkedDataRequest_builder{Resource: runtimeParent("a")}.Build(), runtimeStream[pluginproto.QueryChunkedDataResponse]{ctx: t.Context(), send: func(*pluginproto.QueryChunkedDataResponse) error { return sendErr }})
					} else {
						result <- m.routeHandler().CallRoute(pluginproto.CallRouteRequest_builder{Resource: runtimeParent("a"), Namespace: new("tenant-a")}.Build(), runtimeStream[pluginproto.CallRouteResponse]{ctx: t.Context(), send: func(*pluginproto.CallRouteResponse) error { return sendErr }})
					}
				}()
				receive(t, entered)
				parent := runtimeParent("b")
				if replacement == "revision" {
					parent = runtimeParent("a")
					parent.SetRv("2")
				}
				b, err := m.acquire(t.Context(), parent)
				require.NoError(t, err)
				m.release(b)
				select {
				case <-closed:
					t.Fatal("closed a runtime entry during its stream")
				default:
				}
				close(finish)
				require.ErrorIs(t, receive(t, result), sendErr)
				require.Equal(t, "a", receive(t, closed))
			})
		}
	}
}

func TestResourceRuntimeMissingService(t *testing.T) {
	m := testResourceRuntime(t, 1, func(context.Context, *pluginproto.ResourceObject) (ResourceRuntime, error) {
		return ResourceRuntime{}, nil
	})
	parent := runtimeParent("a")
	_, err := m.health().CheckHealth(t.Context(), pluginproto.CheckHealthRequest_builder{Resource: parent}.Build())
	require.Equal(t, codes.Unimplemented, status.Code(err))
	require.Equal(t, codes.Unimplemented, status.Code(m.dataQuery().QueryChunkedData(pluginproto.QueryChunkedDataRequest_builder{Resource: parent}.Build(), runtimeStream[pluginproto.QueryChunkedDataResponse]{ctx: t.Context()})))
	require.Equal(t, codes.Unimplemented, status.Code(m.routeHandler().CallRoute(pluginproto.CallRouteRequest_builder{Resource: parent, Namespace: new("tenant-a")}.Build(), runtimeStream[pluginproto.CallRouteResponse]{ctx: t.Context()})))
}

func TestResourceRuntimeConcurrentEviction(t *testing.T) {
	var made, cleaned atomic.Int32
	m := testResourceRuntime(t, 2, func(context.Context, *pluginproto.ResourceObject) (ResourceRuntime, error) {
		made.Add(1)
		return ResourceRuntime{Close: func() error { cleaned.Add(1); return nil }}, nil
	})
	var workers sync.WaitGroup
	errs := make(chan error, 100)
	for i := range 100 {
		workers.Go(func() {
			entry, err := m.acquire(t.Context(), runtimeParent(fmt.Sprint(i%5)))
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
	require.NoError(t, m.close())
	require.Equal(t, made.Load(), cleaned.Load())
}

func TestResourceRuntimeLeavesProcessHealthDirect(t *testing.T) {
	var made atomic.Int32
	m := testResourceRuntime(t, 1, func(context.Context, *pluginproto.ResourceObject) (ResourceRuntime, error) {
		made.Add(1)
		return ResourceRuntime{}, nil
	})
	unhealthy := errors.New("runner stopped")
	diagnostics := grpcplugin.NewHealthHandler(m.health().CheckHealth, func(context.Context) error { return unhealthy })
	result, err := diagnostics.CheckHealth(t.Context(), &pluginproto.CheckHealthRequest{})
	require.NoError(t, err)
	require.Equal(t, pluginproto.CheckHealthResponse_HEALTH_STATUS_ERROR, result.GetStatus())
	require.Equal(t, unhealthy.Error(), result.GetMessage())
	require.Zero(t, made.Load())
}

func TestResourceRuntimeCleanupPanic(t *testing.T) {
	m, err := newResourceRuntimeManager(Handlers{}, schema.GroupResource{Group: "example.grafana.app", Resource: "settings"}, func(context.Context, *pluginproto.ResourceObject) (ResourceRuntime, error) {
		return ResourceRuntime{Close: func() error { panic("cleanup failure") }}, nil
	})
	require.NoError(t, err)
	entry, err := m.acquire(t.Context(), runtimeParent("a"))
	require.NoError(t, err)
	m.release(entry)
	require.ErrorContains(t, m.close(), "resource runtime cleanup panicked")
}

func TestResourceRuntimeDirectComposition(t *testing.T) {
	var made atomic.Int32
	directErr := errors.New("direct handler")
	factoryErr := errors.New("factory failed")
	service := &runtimeServices{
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
	m, err := newResourceRuntimeManager(direct, schema.GroupResource{Group: "example.grafana.app", Resource: "settings"}, func(_ context.Context, parent *pluginproto.ResourceObject) (ResourceRuntime, error) {
		made.Add(1)
		if parent.GetName() == "failed" {
			return ResourceRuntime{}, factoryErr
		}
		return ResourceRuntime{}, nil
	}, WithResourceRuntimeCapacity(1))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, m.close()) })
	config := m.config()
	h := config.Handlers
	require.Same(t, direct.Admission, h.Admission)
	require.Same(t, direct.Conversion, h.Conversion)
	require.NotNil(t, h.DataQuery)
	_, err = h.Health.CheckHealth(t.Context(), pluginproto.CheckHealthRequest_builder{Resource: runtimeParent("a")}.Build())
	require.ErrorIs(t, err, directErr)
	stream := runtimeStream[pluginproto.CallRouteResponse]{ctx: t.Context()}
	require.ErrorIs(t, h.RouteHandler.CallRoute(&pluginproto.CallRouteRequest{}, stream), directErr)
	require.EqualValues(t, 1, made.Load())
	parent := runtimeParent("a")
	req := pluginproto.CallRouteRequest_builder{Resource: parent, Namespace: new(parent.GetNamespace())}.Build()
	require.ErrorIs(t, h.RouteHandler.CallRoute(req, stream), directErr)
	require.EqualValues(t, 1, made.Load())
	req.SetResource(runtimeParent("failed"))
	require.ErrorIs(t, h.RouteHandler.CallRoute(req, stream), factoryErr)

	// Data and health services also use their direct fallback.
	m.direct.DataQuery = service
	config = m.config()
	h = config.Handlers
	for _, resource := range []*pluginproto.ResourceObject{nil, parent} {
		err := h.DataQuery.QueryChunkedData(pluginproto.QueryChunkedDataRequest_builder{Resource: resource}.Build(), runtimeStream[pluginproto.QueryChunkedDataResponse]{ctx: t.Context()})
		require.ErrorIs(t, err, directErr)
		_, err = h.Health.CheckHealth(t.Context(), pluginproto.CheckHealthRequest_builder{Resource: resource}.Build())
		require.ErrorIs(t, err, directErr)
	}
}

func TestResourceRuntimeOptions(t *testing.T) {
	factory := func(context.Context, *pluginproto.ResourceObject) (ResourceRuntime, error) {
		return ResourceRuntime{}, nil
	}
	for _, options := range [][]ResourceRuntimeOption{{nil}, {WithResourceRuntimeCapacity(-1)}, {WithResourceRuntimeTTL(-time.Second)}} {
		_, err := newResourceRuntimeManager(Handlers{}, schema.GroupResource{Group: "example.grafana.app", Resource: "settings"}, factory, options...)
		require.Error(t, err)
	}
	for _, tc := range []struct {
		options  []ResourceRuntimeOption
		capacity int
		ttl      time.Duration
	}{
		{nil, 128, 0},
		{[]ResourceRuntimeOption{WithResourceRuntimeCapacity(5), WithResourceRuntimeTTL(time.Minute)}, 5, time.Minute},
		{[]ResourceRuntimeOption{WithResourceRuntimeCapacity(5), WithResourceRuntimeCapacity(0), WithResourceRuntimeTTL(time.Minute), WithResourceRuntimeTTL(0)}, 128, 0},
	} {
		m, err := newResourceRuntimeManager(Handlers{}, schema.GroupResource{Group: "example.grafana.app", Resource: "settings"}, factory, tc.options...)
		require.NoError(t, err)
		require.Equal(t, tc.capacity, m.capacity)
		require.Equal(t, tc.ttl, m.ttl)
		require.NoError(t, m.close())
	}
}

func TestResourceRuntimeTTL(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var made, closed atomic.Int32
		m, err := newResourceRuntimeManager(Handlers{}, schema.GroupResource{Group: "example.grafana.app", Resource: "settings"}, func(context.Context, *pluginproto.ResourceObject) (ResourceRuntime, error) {
			made.Add(1)
			time.Sleep(time.Minute) // Construction time does not count toward TTL.
			return ResourceRuntime{Close: func() error { closed.Add(1); return nil }}, nil
		}, WithResourceRuntimeTTL(time.Minute))
		require.NoError(t, err)
		first, err := m.acquire(t.Context(), runtimeParent("a"))
		require.NoError(t, err)
		time.Sleep(30 * time.Second)
		again, err := m.acquire(t.Context(), runtimeParent("a"))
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
		second, err := m.acquire(t.Context(), runtimeParent("a"))
		require.NoError(t, err)
		require.NotSame(t, first, second)
		require.EqualValues(t, 2, made.Load())
		m.release(first)
		synctest.Wait()
		require.EqualValues(t, 1, closed.Load())
		m.release(second)
		time.Sleep(time.Minute)
		synctest.Wait()
		require.EqualValues(t, 2, closed.Load()) // Idle entries expire without requests.
		require.NoError(t, m.close())
		time.Sleep(time.Hour)
		synctest.Wait()
		require.EqualValues(t, 2, closed.Load())
	})
}

func TestResourceRuntimeTTLTimerCancellation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var closed atomic.Int32
		m, err := newResourceRuntimeManager(Handlers{}, schema.GroupResource{Group: "example.grafana.app", Resource: "settings"}, func(context.Context, *pluginproto.ResourceObject) (ResourceRuntime, error) {
			return ResourceRuntime{Close: func() error { closed.Add(1); return nil }}, nil
		}, WithResourceRuntimeCapacity(1), WithResourceRuntimeTTL(time.Minute))
		require.NoError(t, err)
		first, err := m.acquire(t.Context(), runtimeParent("a"))
		require.NoError(t, err)
		m.release(first)
		second, err := m.acquire(t.Context(), runtimeParent("b"))
		require.NoError(t, err)
		m.release(second)
		synctest.Wait()
		require.EqualValues(t, 1, closed.Load())
		require.Nil(t, first.timer)
		require.NoError(t, m.close())
		require.Nil(t, second.timer)
		time.Sleep(time.Hour)
		synctest.Wait()
		require.EqualValues(t, 2, closed.Load())
	})
}

func TestResourceRuntimeRouteParentValidation(t *testing.T) {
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
			m := testResourceRuntime(t, 1, func(context.Context, *pluginproto.ResourceObject) (ResourceRuntime, error) {
				made.Add(1)
				return ResourceRuntime{}, nil
			})
			parent := runtimeParent("a")
			parent.SetGroup(tc.group)
			parent.SetVersion(tc.version)
			parent.SetNamespace(tc.namespace)
			original := proto.Clone(parent)
			req := pluginproto.CallRouteRequest_builder{
				Resource: parent, Group: new("example.grafana.app"), Version: new("v1"), Namespace: new(tc.routeNamespace),
			}.Build()
			err := m.routeHandler().CallRoute(req, runtimeStream[pluginproto.CallRouteResponse]{ctx: t.Context()})
			if tc.valid {
				require.Equal(t, codes.Unimplemented, status.Code(err))
				require.EqualValues(t, 1, made.Load())
			} else if tc.group == "" {
				// An unspecified group does not match this runtime's scope.
				require.Equal(t, codes.Unimplemented, status.Code(err))
				require.Zero(t, made.Load())
			} else {
				require.Equal(t, codes.InvalidArgument, status.Code(err))
				require.Zero(t, made.Load())
			}
			require.True(t, proto.Equal(original, parent))
		})
	}
}

func TestWithResourceRuntime(t *testing.T) {
	var made, closed atomic.Int32
	service := &runtimeServices{
		data: func(*pluginproto.QueryChunkedDataRequest, grpc.ServerStreamingServer[pluginproto.QueryChunkedDataResponse]) error {
			return nil
		},
		route: func(*pluginproto.CallRouteRequest, grpc.ServerStreamingServer[pluginproto.CallRouteResponse]) error {
			return nil
		},
	}
	factory := func(context.Context, *pluginproto.ResourceObject) (ResourceRuntime, error) {
		made.Add(1)
		return ResourceRuntime{DataQuery: service, RouteHandler: service, Health: HealthCheckFunc(func(context.Context, *pluginproto.CheckHealthRequest) (*pluginproto.CheckHealthResponse, error) {
			return &pluginproto.CheckHealthResponse{}, nil
		}), Close: func() error { closed.Add(1); return nil }}, nil
	}
	direct := Handlers{Admission: &pluginproto.UnimplementedAdmissionServiceServer{}, Conversion: &pluginproto.UnimplementedConversionServiceServer{}}
	config := Config{Handlers: direct}
	err := config.WithResourceRuntime(schema.GroupResource{Group: "example.grafana.app", Resource: "settings"}, factory)
	require.NoError(t, err)
	require.Same(t, direct.Admission, config.Handlers.Admission)
	require.Same(t, direct.Conversion, config.Handlers.Conversion)
	parent := runtimeParent("a")
	// Health alone initializes the runtime; queries and routes reuse it.
	_, err = config.Handlers.Health.CheckHealth(t.Context(), pluginproto.CheckHealthRequest_builder{Resource: parent}.Build())
	require.NoError(t, err)
	require.EqualValues(t, 1, made.Load())
	require.NoError(t, config.Handlers.DataQuery.QueryChunkedData(pluginproto.QueryChunkedDataRequest_builder{Resource: parent}.Build(), runtimeStream[pluginproto.QueryChunkedDataResponse]{ctx: t.Context()}))
	require.NoError(t, config.Handlers.RouteHandler.CallRoute(pluginproto.CallRouteRequest_builder{Resource: parent, Namespace: new(parent.GetNamespace())}.Build(), runtimeStream[pluginproto.CallRouteResponse]{ctx: t.Context()}))
	require.EqualValues(t, 1, made.Load())
	require.NoError(t, config.Close())
	require.NoError(t, config.Close())
	require.EqualValues(t, 1, closed.Load())
	for _, tc := range []struct {
		factory ResourceRuntimeFactory
		options []ResourceRuntimeOption
	}{
		{nil, nil}, {factory, []ResourceRuntimeOption{WithResourceRuntimeCapacity(-1)}},
	} {
		config := Config{Handlers: direct}
		err := config.WithResourceRuntime(schema.GroupResource{Group: "example.grafana.app", Resource: "settings"}, tc.factory, tc.options...)
		require.Error(t, err)
		require.Nil(t, config.Close)
		require.Nil(t, config.Handlers.RouteHandler)
	}
}

func TestResourceRuntimeScope(t *testing.T) {
	for _, withDirect := range []bool{false, true} {
		t.Run(fmt.Sprint("direct=", withDirect), func(t *testing.T) {
			var made atomic.Int32
			directErr, factoryErr := errors.New("direct handler"), errors.New("runtime factory")
			direct := Handlers{}
			if withDirect {
				h := &runtimeServices{
					data: func(*pluginproto.QueryChunkedDataRequest, grpc.ServerStreamingServer[pluginproto.QueryChunkedDataResponse]) error {
						return directErr
					},
					route: func(*pluginproto.CallRouteRequest, grpc.ServerStreamingServer[pluginproto.CallRouteResponse]) error {
						return directErr
					},
				}
				direct = Handlers{DataQuery: h, RouteHandler: h, Health: HealthCheckFunc(func(context.Context, *pluginproto.CheckHealthRequest) (*pluginproto.CheckHealthResponse, error) {
					return nil, directErr
				})}
			}
			config := Config{Handlers: direct}
			err := config.WithResourceRuntime(schema.GroupResource{Group: "example.grafana.app", Resource: "settings"}, func(context.Context, *pluginproto.ResourceObject) (ResourceRuntime, error) {
				made.Add(1)
				return ResourceRuntime{}, factoryErr
			})
			require.NoError(t, err)
			defer func() { require.NoError(t, config.Close()) }()
			for _, tc := range []struct {
				group, resource string
				match           bool
			}{
				{"example.grafana.app", "settings", true},
				{"other.grafana.app", "settings", false},
				{"example.grafana.app", "widgets", false},
				{"other.grafana.app", "widgets", false},
			} {
				parent := runtimeParent("a")
				parent.SetGroup(tc.group)
				parent.SetResource(tc.resource)
				parent.SetVersion("v2")
				parent.SetNamespace("another-tenant")
				if !tc.match {
					parent.SetRv("")
				} // Unmanaged parents do not need a runtime cache key.
				before := made.Load()
				dataErr := config.Handlers.DataQuery.QueryChunkedData(pluginproto.QueryChunkedDataRequest_builder{Resource: parent}.Build(), runtimeStream[pluginproto.QueryChunkedDataResponse]{ctx: t.Context()})
				routeErr := config.Handlers.RouteHandler.CallRoute(pluginproto.CallRouteRequest_builder{Resource: parent, Group: new(tc.group), Namespace: new(parent.GetNamespace())}.Build(), runtimeStream[pluginproto.CallRouteResponse]{ctx: t.Context()})
				_, healthErr := config.Handlers.Health.CheckHealth(t.Context(), pluginproto.CheckHealthRequest_builder{Resource: parent}.Build())
				for _, got := range []error{dataErr, routeErr, healthErr} {
					if tc.match {
						require.ErrorIs(t, got, factoryErr)
					} else if withDirect {
						require.ErrorIs(t, got, directErr)
					} else {
						require.Equal(t, codes.Unimplemented, status.Code(got))
					}
				}
				if tc.match {
					require.Equal(t, before+3, made.Load())
				} else {
					require.Equal(t, before, made.Load())
				}
			}
		})
	}
}

func TestResourceRuntimeRequiresScope(t *testing.T) {
	factory := func(context.Context, *pluginproto.ResourceObject) (ResourceRuntime, error) {
		t.Fatal("unexpected factory call")
		return ResourceRuntime{}, nil
	}
	for _, scope := range [][2]string{{"", "settings"}, {"example.grafana.app", ""}, {"", ""}} {
		config := Config{}
		err := config.WithResourceRuntime(schema.GroupResource{Group: scope[0], Resource: scope[1]}, factory)
		require.ErrorContains(t, err, "group and resource")
		require.Nil(t, config.Close)
	}
}

func TestConfigMultipleResourceRuntimes(t *testing.T) {
	directErr := errors.New("direct")
	closeErr := errors.New("custom cleanup")
	var customClosed int
	direct := &runtimeServices{
		data: func(*pluginproto.QueryChunkedDataRequest, grpc.ServerStreamingServer[pluginproto.QueryChunkedDataResponse]) error {
			return directErr
		},
		route: func(*pluginproto.CallRouteRequest, grpc.ServerStreamingServer[pluginproto.CallRouteResponse]) error {
			return directErr
		},
	}
	config := Config{PluginID: "example", Handlers: Handlers{DataQuery: direct, RouteHandler: direct, Health: HealthCheckFunc(func(context.Context, *pluginproto.CheckHealthRequest) (*pluginproto.CheckHealthResponse, error) {
		return nil, directErr
	})}, Close: func() error { customClosed++; return closeErr }}
	made, closed := map[string]int{}, map[string]int{}
	factory := func(_ context.Context, parent *pluginproto.ResourceObject) (ResourceRuntime, error) {
		name := parent.GetResource()
		made[name]++
		responseErr := errors.New(name)
		service := &runtimeServices{
			data: func(*pluginproto.QueryChunkedDataRequest, grpc.ServerStreamingServer[pluginproto.QueryChunkedDataResponse]) error {
				return responseErr
			},
			route: func(*pluginproto.CallRouteRequest, grpc.ServerStreamingServer[pluginproto.CallRouteResponse]) error {
				return responseErr
			},
		}
		return ResourceRuntime{DataQuery: service, RouteHandler: service, Health: HealthCheckFunc(func(context.Context, *pluginproto.CheckHealthRequest) (*pluginproto.CheckHealthResponse, error) {
			return nil, responseErr
		}), Close: func() error { closed[name]++; return responseErr }}, nil
	}
	for _, name := range []string{"settings", "widgets"} {
		require.NoError(t, config.WithResourceRuntime(schema.GroupResource{Group: "example.grafana.app", Resource: name}, factory))
	}
	require.Equal(t, "example", config.PluginID)
	before := config.Handlers
	require.ErrorContains(t, config.WithResourceRuntime(schema.GroupResource{Group: "example.grafana.app", Resource: "settings"}, factory), "already registered")
	require.Error(t, config.WithResourceRuntime(schema.GroupResource{Group: "example.grafana.app", Resource: "invalid"}, nil))
	require.Same(t, before.RouteHandler, config.Handlers.RouteHandler)
	for _, name := range []string{"settings", "widgets", "other"} {
		parent := runtimeParent("same-name")
		parent.SetResource(name)
		want := name
		if name == "other" {
			want = "direct"
		}
		_, err := config.Handlers.Health.CheckHealth(t.Context(), pluginproto.CheckHealthRequest_builder{Resource: parent}.Build())
		require.EqualError(t, err, want)
		require.EqualError(t, config.Handlers.DataQuery.QueryChunkedData(pluginproto.QueryChunkedDataRequest_builder{Resource: parent}.Build(), runtimeStream[pluginproto.QueryChunkedDataResponse]{ctx: t.Context()}), want)
		require.EqualError(t, config.Handlers.RouteHandler.CallRoute(pluginproto.CallRouteRequest_builder{Resource: parent, Namespace: new(parent.GetNamespace())}.Build(), runtimeStream[pluginproto.CallRouteResponse]{ctx: t.Context()}), want)
	}
	require.Equal(t, map[string]int{"settings": 1, "widgets": 1}, made)
	err := config.Close()
	require.ErrorIs(t, err, closeErr)
	require.ErrorContains(t, err, "settings")
	require.ErrorContains(t, err, "widgets")
	require.ErrorIs(t, config.Close(), closeErr)
	require.Equal(t, map[string]int{"settings": 1, "widgets": 1}, closed)
	require.Equal(t, 1, customClosed)
}
