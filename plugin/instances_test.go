package plugin

import (
	"context"

	sdkmanifest "github.com/grafana/grafana-plugin-sdk-go/v3/manifest"

	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	pluginproto "github.com/grafana/grafana-plugin-sdk-go/v3/genproto/v3/plugin"
	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/grpcplugin"
	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/pluginconfig"
	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/pluginconfig/settings"
)

func runtimeParent(name string) *pluginproto.ResourceObject {
	return pluginproto.ResourceObject_builder{
		Namespace: new("tenant-a"), Group: new("example.grafana.app"), Version: new("v1"),
		Resource: new("settings"), Name: new(name), Rv: new("1"), Raw: []byte(`{"spec":{}}`),
	}.Build()
}

func testInstance(t *testing.T, capacity int, factory InstanceFactoryFunc) *instanceManager {
	t.Helper()
	m, err := newInstanceManager("", Handlers{}, schema.GroupResource{Group: "example.grafana.app", Resource: "settings"}, factory, InstanceConfig{Capacity: capacity})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, m.close()) })
	return m
}

func TestInstanceConfig(t *testing.T) {
	_, err := newInstanceManager("", Handlers{}, schema.GroupResource{Group: "example.grafana.app", Resource: "settings"}, nil, InstanceConfig{})
	require.ErrorContains(t, err, "factory")
	_, err = newInstanceManager("", Handlers{}, schema.GroupResource{Group: "example.grafana.app", Resource: "settings"}, func(context.Context, *pluginproto.ResourceObject) (Instance, error) {
		return Instance{}, nil
	}, InstanceConfig{Capacity: -1})
	require.ErrorContains(t, err, "capacity")
	m := testInstance(t, 0, func(context.Context, *pluginproto.ResourceObject) (Instance, error) {
		return Instance{}, nil
	})
	require.Equal(t, 128, m.limits.Capacity)
}

func TestInstanceKeyAndParentCopy(t *testing.T) {
	var made atomic.Int32
	m := testInstance(t, 20, func(_ context.Context, parent *pluginproto.ResourceObject) (Instance, error) {
		made.Add(1)
		parent.SetRaw([]byte(`{"changed":true}`))
		parent.SetName("changed")
		parent.GetDecryptedSecureValues()["password"] = "changed"
		return Instance{}, nil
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

func TestInstanceLRUAndLeases(t *testing.T) {
	closed := make(chan string, 10)
	var made atomic.Int32
	m := testInstance(t, 2, func(_ context.Context, parent *pluginproto.ResourceObject) (Instance, error) {
		made.Add(1)
		return Instance{Close: func() error { closed <- parent.GetName(); return nil }}, nil
	})
	get := func(name string) *instanceEntry {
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
		t.Fatalf("closed active instance entry %s", name)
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
		t.Fatal("timed out waiting for instance operation")
	}
	var zero T
	return zero
}

func waitForRefs(t *testing.T, m *instanceManager, parent *pluginproto.ResourceObject, refs int) {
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
	m := testInstance(t, 1, func(ctx context.Context, _ *pluginproto.ResourceObject) (Instance, error) {
		made.Add(1)
		close(entered)
		select {
		case <-proceed:
			return Instance{}, nil
		case <-ctx.Done():
			return Instance{}, ctx.Err()
		}
	})
	parent := runtimeParent("a")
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
	m := testInstance(t, 1, func(ctx context.Context, _ *pluginproto.ResourceObject) (Instance, error) {
		if made.Add(1) == 1 {
			<-ctx.Done()
			close(canceled)
			<-finish
			return Instance{}, ctx.Err()
		}
		return Instance{}, nil
	})
	parent := runtimeParent("a")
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
			m := testInstance(t, 1, func(context.Context, *pluginproto.ResourceObject) (Instance, error) {
				if made.Add(1) > 1 {
					return Instance{}, nil
				}
				handlers := Instance{Close: func() error { cleaned.Add(1); return nil }}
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

func TestInstanceCloseCancelsFactoryAndWaitsForLeases(t *testing.T) {
	canceled := make(chan struct{})
	closed := make(chan string, 2)
	m, err := newInstanceManager("", Handlers{}, schema.GroupResource{Group: "example.grafana.app", Resource: "settings"}, func(ctx context.Context, parent *pluginproto.ResourceObject) (Instance, error) {
		if parent.GetName() == "building" {
			<-ctx.Done()
			close(canceled)
		}
		return Instance{Close: func() error { closed <- parent.GetName(); return nil }}, nil
	}, InstanceConfig{})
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
		t.Fatal("Close returned while an instance entry was in use")
	default:
	}
	m.release(active)
	require.NoError(t, receive(t, done))
	require.NoError(t, receive(t, done))
	require.Equal(t, "active", receive(t, closed))
}

func TestInstanceCloseErrors(t *testing.T) {
	want := errors.New("cleanup failed")
	m, err := newInstanceManager("", Handlers{}, schema.GroupResource{Group: "example.grafana.app", Resource: "settings"}, func(context.Context, *pluginproto.ResourceObject) (Instance, error) {
		return Instance{Close: func() error { return want }}, nil
	}, InstanceConfig{})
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

func TestInstanceHandlerDispatchAndRouteScope(t *testing.T) {
	var made atomic.Int32
	type callerKey struct{}
	m := testInstance(t, 2, func(_ context.Context, parent *pluginproto.ResourceObject) (Instance, error) {
		made.Add(1)
		service := &runtimeServices{
			data: func(req *pluginproto.QueryChunkedDataRequest, stream grpc.ServerStreamingServer[pluginproto.QueryChunkedDataResponse]) error {
				return stream.Send(pluginproto.QueryChunkedDataResponse_builder{RefId: new(req.GetQueries()[0].GetRefId())}.Build())
			},
			route: func(_ *pluginproto.CallRouteRequest, stream grpc.ServerStreamingServer[pluginproto.CallRouteResponse]) error {
				return stream.Send(pluginproto.CallRouteResponse_builder{Body: []byte(parent.GetNamespace())}.Build())
			},
		}
		health := CheckHealthHandlerFunc(func(ctx context.Context, _ *pluginproto.CheckHealthRequest) (*pluginproto.CheckHealthResponse, error) {
			return pluginproto.CheckHealthResponse_builder{Message: new(fmt.Sprint(ctx.Value(callerKey{})))}.Build(), nil
		})
		return Instance{QueryChunkedData: service, CallRoute: service, CheckHealth: health}, nil
	})
	parent := runtimeParent("a")
	for _, caller := range []string{"alice", "bob"} {
		res, err := m.CheckHealth(context.WithValue(t.Context(), callerKey{}, caller), pluginproto.CheckHealthRequest_builder{Resource: parent}.Build())
		require.NoError(t, err)
		require.Equal(t, caller, res.GetMessage())
	}
	var ref string
	err := m.QueryChunkedData(pluginproto.QueryChunkedDataRequest_builder{Resource: parent, Queries: []*pluginproto.DataQuery{pluginproto.DataQuery_builder{RefId: new("A")}.Build()}}.Build(), runtimeStream[pluginproto.QueryChunkedDataResponse]{ctx: t.Context(), send: func(res *pluginproto.QueryChunkedDataResponse) error { ref = res.GetRefId(); return nil }})
	require.NoError(t, err)
	require.Equal(t, "A", ref)
	routeParent := proto.Clone(parent).(*pluginproto.ResourceObject)
	req := pluginproto.CallRouteRequest_builder{Resource: routeParent, Group: new(parent.GetGroup()), Version: new(parent.GetVersion()), Namespace: new(parent.GetNamespace())}.Build()
	var body string
	stream := runtimeStream[pluginproto.CallRouteResponse]{ctx: t.Context(), send: func(res *pluginproto.CallRouteResponse) error { body = string(res.GetBody()); return nil }}
	require.NoError(t, m.CallRoute(req, stream))
	require.Equal(t, "tenant-a", body)
	require.EqualValues(t, 1, made.Load())
	require.Equal(t, "tenant-a", routeParent.GetNamespace())
	req.SetNamespace("tenant-b")
	routeParent.SetNamespace("tenant-b")
	require.NoError(t, m.CallRoute(req, stream))
	require.Equal(t, "tenant-b", body)
	require.EqualValues(t, 2, made.Load())
	routeParent.SetNamespace("tenant-a")
	require.Equal(t, codes.InvalidArgument, status.Code(m.CallRoute(req, stream)))
}

func TestInstanceStreamKeepsLeaseUntilReturn(t *testing.T) {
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
				m := testInstance(t, 1, func(_ context.Context, parent *pluginproto.ResourceObject) (Instance, error) {
					return Instance{QueryChunkedData: service, CallRoute: service, Close: func() error { closed <- parent.GetName(); return nil }}, nil
				})
				result := make(chan error, 1)
				sendErr := errors.New("stream closed")
				go func() {
					if kind == "data" {
						result <- m.QueryChunkedData(pluginproto.QueryChunkedDataRequest_builder{Resource: runtimeParent("a")}.Build(), runtimeStream[pluginproto.QueryChunkedDataResponse]{ctx: t.Context(), send: func(*pluginproto.QueryChunkedDataResponse) error { return sendErr }})
					} else {
						result <- m.CallRoute(pluginproto.CallRouteRequest_builder{Resource: runtimeParent("a"), Namespace: new("tenant-a")}.Build(), runtimeStream[pluginproto.CallRouteResponse]{ctx: t.Context(), send: func(*pluginproto.CallRouteResponse) error { return sendErr }})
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
					t.Fatal("closed an instance entry during its stream")
				default:
				}
				close(finish)
				require.ErrorIs(t, receive(t, result), sendErr)
				require.Equal(t, "a", receive(t, closed))
			})
		}
	}
}

func TestInstanceMissingService(t *testing.T) {
	m := testInstance(t, 1, func(context.Context, *pluginproto.ResourceObject) (Instance, error) {
		return Instance{}, nil
	})
	parent := runtimeParent("a")
	_, err := m.CheckHealth(t.Context(), pluginproto.CheckHealthRequest_builder{Resource: parent}.Build())
	require.Equal(t, codes.Unimplemented, status.Code(err))
	require.Equal(t, codes.Unimplemented, status.Code(m.QueryChunkedData(pluginproto.QueryChunkedDataRequest_builder{Resource: parent}.Build(), runtimeStream[pluginproto.QueryChunkedDataResponse]{ctx: t.Context()})))
	require.Equal(t, codes.Unimplemented, status.Code(m.CallRoute(pluginproto.CallRouteRequest_builder{Resource: parent, Namespace: new("tenant-a")}.Build(), runtimeStream[pluginproto.CallRouteResponse]{ctx: t.Context()})))
}

func TestInstanceConcurrentEviction(t *testing.T) {
	var made, cleaned atomic.Int32
	m := testInstance(t, 2, func(context.Context, *pluginproto.ResourceObject) (Instance, error) {
		made.Add(1)
		return Instance{Close: func() error { cleaned.Add(1); return nil }}, nil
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

func TestInstanceLeavesProcessHealthDirect(t *testing.T) {
	var made atomic.Int32
	m := testInstance(t, 1, func(context.Context, *pluginproto.ResourceObject) (Instance, error) {
		made.Add(1)
		return Instance{}, nil
	})
	unhealthy := errors.New("runner stopped")
	diagnostics := grpcplugin.NewHealthHandler(m.CheckHealth, func(context.Context) error { return unhealthy })
	result, err := diagnostics.CheckHealth(t.Context(), &pluginproto.CheckHealthRequest{})
	require.NoError(t, err)
	require.Equal(t, pluginproto.CheckHealthResponse_HEALTH_STATUS_ERROR, result.GetStatus())
	require.Equal(t, unhealthy.Error(), result.GetMessage())
	require.Zero(t, made.Load())
}

func TestInstanceCleanupPanic(t *testing.T) {
	m, err := newInstanceManager("", Handlers{}, schema.GroupResource{Group: "example.grafana.app", Resource: "settings"}, func(context.Context, *pluginproto.ResourceObject) (Instance, error) {
		return Instance{Close: func() error { panic("cleanup failure") }}, nil
	}, InstanceConfig{})
	require.NoError(t, err)
	entry, err := m.acquire(t.Context(), runtimeParent("a"))
	require.NoError(t, err)
	m.release(entry)
	require.ErrorContains(t, m.close(), "instance cleanup panicked")
}

func TestInstanceDirectComposition(t *testing.T) {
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
		Admission:  &pluginproto.UnimplementedAdmissionServiceServer{},
		Conversion: &pluginproto.UnimplementedConversionServiceServer{},
		CallRoute:  service,
		CheckHealth: CheckHealthHandlerFunc(func(context.Context, *pluginproto.CheckHealthRequest) (*pluginproto.CheckHealthResponse, error) {
			return nil, directErr
		}),
	}
	m, err := newInstanceManager("", direct, schema.GroupResource{Group: "example.grafana.app", Resource: "settings"}, func(_ context.Context, parent *pluginproto.ResourceObject) (Instance, error) {
		made.Add(1)
		if parent.GetName() == "failed" {
			return Instance{}, factoryErr
		}
		return Instance{}, nil
	}, InstanceConfig{Capacity: 1})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, m.close()) })
	h := m.handlers()
	require.Same(t, direct.Admission, h.Admission)
	require.Same(t, direct.Conversion, h.Conversion)
	require.NotNil(t, h.QueryChunkedData)
	_, err = h.CheckHealth.CheckHealth(t.Context(), pluginproto.CheckHealthRequest_builder{Resource: runtimeParent("a")}.Build())
	require.ErrorIs(t, err, directErr)
	stream := runtimeStream[pluginproto.CallRouteResponse]{ctx: t.Context()}
	require.ErrorIs(t, h.CallRoute.CallRoute(&pluginproto.CallRouteRequest{}, stream), directErr)
	require.EqualValues(t, 1, made.Load())
	parent := runtimeParent("a")
	req := pluginproto.CallRouteRequest_builder{Resource: parent, Namespace: new(parent.GetNamespace())}.Build()
	require.ErrorIs(t, h.CallRoute.CallRoute(req, stream), directErr)
	require.EqualValues(t, 1, made.Load())
	req.SetResource(runtimeParent("failed"))
	require.ErrorIs(t, h.CallRoute.CallRoute(req, stream), factoryErr)

	// Data and health services also use their direct fallback.
	m.direct.QueryChunkedData = service
	h = m.handlers()
	for _, resource := range []*pluginproto.ResourceObject{nil, parent} {
		err := h.QueryChunkedData.QueryChunkedData(pluginproto.QueryChunkedDataRequest_builder{Resource: resource}.Build(), runtimeStream[pluginproto.QueryChunkedDataResponse]{ctx: t.Context()})
		require.ErrorIs(t, err, directErr)
		_, err = h.CheckHealth.CheckHealth(t.Context(), pluginproto.CheckHealthRequest_builder{Resource: resource}.Build())
		require.ErrorIs(t, err, directErr)
	}
}

func TestInstanceDefaults(t *testing.T) {
	factory := func(context.Context, *pluginproto.ResourceObject) (Instance, error) { return Instance{}, nil }
	resource := schema.GroupResource{Group: "example.grafana.app", Resource: "settings"}
	for _, defaults := range []InstanceConfig{{Capacity: -1}, {TTL: -time.Second}, {IdleTimeout: -time.Second}} {
		_, err := newInstanceManager("", Handlers{}, resource, factory, defaults)
		require.Error(t, err)
	}
	defaults := InstanceConfig{Capacity: 5, TTL: time.Minute, IdleTimeout: time.Second}
	m, err := newInstanceManager("", Handlers{}, resource, factory, defaults)
	require.NoError(t, err)
	require.Equal(t, defaults, m.limits)
	require.NoError(t, m.close())
}

func TestInstanceTTL(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var made, closed atomic.Int32
		m, err := newInstanceManager("", Handlers{}, schema.GroupResource{Group: "example.grafana.app", Resource: "settings"}, func(context.Context, *pluginproto.ResourceObject) (Instance, error) {
			made.Add(1)
			time.Sleep(time.Minute) // Construction time does not count toward TTL.
			return Instance{Close: func() error { closed.Add(1); return nil }}, nil
		}, InstanceConfig{TTL: time.Minute})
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

func TestInstanceTTLTimerCancellation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var closed atomic.Int32
		m, err := newInstanceManager("", Handlers{}, schema.GroupResource{Group: "example.grafana.app", Resource: "settings"}, func(context.Context, *pluginproto.ResourceObject) (Instance, error) {
			return Instance{Close: func() error { closed.Add(1); return nil }}, nil
		}, InstanceConfig{Capacity: 1, TTL: time.Minute})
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

func TestInstanceRouteInheritsNamespace(t *testing.T) {
	var created []string
	m := testInstance(t, 2, func(_ context.Context, parent *pluginproto.ResourceObject) (Instance, error) {
		created = append(created, parent.GetNamespace())
		return Instance{}, nil
	})
	parent := runtimeParent("a")
	parent.ClearNamespace()
	for _, namespace := range []string{"tenant-a", "tenant-b", "tenant-a"} {
		req := pluginproto.CallRouteRequest_builder{Resource: parent, Group: new("example.grafana.app"), Version: new("v1"), Namespace: new(namespace)}.Build()
		err := m.CallRoute(req, runtimeStream[pluginproto.CallRouteResponse]{ctx: t.Context()})
		require.Equal(t, codes.Unimplemented, status.Code(err))
		require.False(t, req.GetResource().HasNamespace())
	}
	require.Equal(t, []string{"tenant-a", "tenant-b"}, created)
}

func TestInstanceRouteParentValidation(t *testing.T) {
	for _, tc := range []struct {
		name                                      string
		group, version, namespace, routeNamespace string
		valid                                     bool
	}{
		{"missing group", "", "v1", "tenant-a", "tenant-a", false},
		{"missing version", "example.grafana.app", "", "tenant-a", "tenant-a", false},
		{"explicit cluster scope", "example.grafana.app", "v1", "", "tenant-a", false},
		{"different namespace", "example.grafana.app", "v1", "tenant-b", "tenant-a", false},
		{"namespaced parent on cluster route", "example.grafana.app", "v1", "tenant-a", "", false},
		{"different group", "other.grafana.app", "v1", "tenant-a", "tenant-a", false},
		{"cluster parent", "example.grafana.app", "v1", "", "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var made atomic.Int32
			m := testInstance(t, 1, func(context.Context, *pluginproto.ResourceObject) (Instance, error) {
				made.Add(1)
				return Instance{}, nil
			})
			parent := runtimeParent("a")
			parent.SetGroup(tc.group)
			parent.SetVersion(tc.version)
			parent.SetNamespace(tc.namespace)
			original := proto.Clone(parent)
			req := pluginproto.CallRouteRequest_builder{
				Resource: parent, Group: new("example.grafana.app"), Version: new("v1"), Namespace: new(tc.routeNamespace),
			}.Build()
			err := m.CallRoute(req, runtimeStream[pluginproto.CallRouteResponse]{ctx: t.Context()})
			if tc.valid {
				require.Equal(t, codes.Unimplemented, status.Code(err))
				require.EqualValues(t, 1, made.Load())
			} else if tc.group == "" {
				// An unspecified group does not match this instance's scope.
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

func TestManageInstances(t *testing.T) {
	var made, closed atomic.Int32
	service := &runtimeServices{
		data: func(*pluginproto.QueryChunkedDataRequest, grpc.ServerStreamingServer[pluginproto.QueryChunkedDataResponse]) error {
			return nil
		},
		route: func(*pluginproto.CallRouteRequest, grpc.ServerStreamingServer[pluginproto.CallRouteResponse]) error {
			return nil
		},
	}
	factory := func(context.Context, *pluginproto.ResourceObject) (Instance, error) {
		made.Add(1)
		return Instance{QueryChunkedData: service, CallRoute: service, CheckHealth: CheckHealthHandlerFunc(func(context.Context, *pluginproto.CheckHealthRequest) (*pluginproto.CheckHealthResponse, error) {
			return &pluginproto.CheckHealthResponse{}, nil
		}), Close: func() error { closed.Add(1); return nil }}, nil
	}
	direct := Handlers{Admission: &pluginproto.UnimplementedAdmissionServiceServer{}, Conversion: &pluginproto.UnimplementedConversionServiceServer{}}
	config := RunOpts{Handlers: direct}
	err := config.ManageInstances(schema.GroupResource{Group: "example.grafana.app", Resource: "settings"}, factory)
	require.NoError(t, err)
	require.Same(t, direct.Admission, config.Handlers.Admission)
	require.Same(t, direct.Conversion, config.Handlers.Conversion)
	parent := runtimeParent("a")
	// Health alone initializes the instance; queries and routes reuse it.
	_, err = config.Handlers.CheckHealth.CheckHealth(t.Context(), pluginproto.CheckHealthRequest_builder{Resource: parent}.Build())
	require.NoError(t, err)
	require.EqualValues(t, 1, made.Load())
	require.NoError(t, config.Handlers.QueryChunkedData.QueryChunkedData(pluginproto.QueryChunkedDataRequest_builder{Resource: parent}.Build(), runtimeStream[pluginproto.QueryChunkedDataResponse]{ctx: t.Context()}))
	require.NoError(t, config.Handlers.CallRoute.CallRoute(pluginproto.CallRouteRequest_builder{Resource: parent, Namespace: new(parent.GetNamespace())}.Build(), runtimeStream[pluginproto.CallRouteResponse]{ctx: t.Context()}))
	require.EqualValues(t, 1, made.Load())
	require.NoError(t, config.Close())
	require.NoError(t, config.Close())
	require.EqualValues(t, 1, closed.Load())
	for _, tc := range []struct {
		factory  InstanceFactoryFunc
		defaults InstanceConfig
	}{
		{nil, InstanceConfig{}}, {factory, InstanceConfig{Capacity: -1}},
	} {
		config := RunOpts{Handlers: direct, InstanceDefaults: tc.defaults}
		err := config.ManageInstances(schema.GroupResource{Group: "example.grafana.app", Resource: "settings"}, tc.factory)
		require.Error(t, err)
		require.Nil(t, config.Close)
		require.Nil(t, config.Handlers.CallRoute)
	}
}

func TestInstanceScope(t *testing.T) {
	for _, withDirect := range []bool{false, true} {
		t.Run(fmt.Sprint("direct=", withDirect), func(t *testing.T) {
			var made atomic.Int32
			directErr, factoryErr := errors.New("direct handler"), errors.New("instance factory")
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
				direct = Handlers{QueryChunkedData: h, CallRoute: h, CheckHealth: CheckHealthHandlerFunc(func(context.Context, *pluginproto.CheckHealthRequest) (*pluginproto.CheckHealthResponse, error) {
					return nil, directErr
				})}
			}
			config := RunOpts{Handlers: direct}
			err := config.ManageInstances(schema.GroupResource{Group: "example.grafana.app", Resource: "settings"}, func(context.Context, *pluginproto.ResourceObject) (Instance, error) {
				made.Add(1)
				return Instance{}, factoryErr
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
				} // Unmanaged parents do not need an instance cache key.
				before := made.Load()
				dataErr := config.Handlers.QueryChunkedData.QueryChunkedData(pluginproto.QueryChunkedDataRequest_builder{Resource: parent}.Build(), runtimeStream[pluginproto.QueryChunkedDataResponse]{ctx: t.Context()})
				routeErr := config.Handlers.CallRoute.CallRoute(pluginproto.CallRouteRequest_builder{Resource: parent, Group: new(tc.group), Namespace: new(parent.GetNamespace())}.Build(), runtimeStream[pluginproto.CallRouteResponse]{ctx: t.Context()})
				_, healthErr := config.Handlers.CheckHealth.CheckHealth(t.Context(), pluginproto.CheckHealthRequest_builder{Resource: parent}.Build())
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

func TestInstanceRequiresScope(t *testing.T) {
	factory := func(context.Context, *pluginproto.ResourceObject) (Instance, error) {
		t.Fatal("unexpected factory call")
		return Instance{}, nil
	}
	for _, scope := range [][2]string{{"", "settings"}, {"example.grafana.app", ""}, {"", ""}} {
		config := RunOpts{}
		err := config.ManageInstances(schema.GroupResource{Group: scope[0], Resource: scope[1]}, factory)
		require.ErrorContains(t, err, "group and resource")
		require.Nil(t, config.Close)
	}
}

func TestServeOptsMultipleInstances(t *testing.T) {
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
	config := RunOpts{Manifest: sdkmanifest.PluginManifest{ID: "example-app", APIs: []sdkmanifest.GroupDefinition{settingsAPI("example-app")}, Server: true}, Handlers: Handlers{QueryChunkedData: direct, CallRoute: direct, CheckHealth: CheckHealthHandlerFunc(func(context.Context, *pluginproto.CheckHealthRequest) (*pluginproto.CheckHealthResponse, error) {
		return nil, directErr
	})}, Close: func() error { customClosed++; return closeErr }}
	made, closed := map[string]int{}, map[string]int{}
	factory := func(_ context.Context, parent *pluginproto.ResourceObject) (Instance, error) {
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
		return Instance{QueryChunkedData: service, CallRoute: service, CheckHealth: CheckHealthHandlerFunc(func(context.Context, *pluginproto.CheckHealthRequest) (*pluginproto.CheckHealthResponse, error) {
			return nil, responseErr
		}), Close: func() error { closed[name]++; return responseErr }}, nil
	}
	for _, name := range []string{"settings", "widgets"} {
		require.NoError(t, config.ManageInstances(schema.GroupResource{Group: "example.grafana.app", Resource: name}, factory))
	}
	require.Equal(t, "example-app", config.Manifest.ID)
	before := config.Handlers
	require.ErrorContains(t, config.ManageInstances(schema.GroupResource{Group: "example.grafana.app", Resource: "settings"}, factory), "already registered")
	require.Error(t, config.ManageInstances(schema.GroupResource{Group: "example.grafana.app", Resource: "invalid"}, nil))
	require.Same(t, before.CallRoute, config.Handlers.CallRoute)
	for _, name := range []string{"settings", "widgets", "other-app"} {
		parent := runtimeParent("same-name")
		parent.SetResource(name)
		want := name
		if name == "other-app" {
			want = "direct"
		}
		_, err := config.Handlers.CheckHealth.CheckHealth(t.Context(), pluginproto.CheckHealthRequest_builder{Resource: parent}.Build())
		require.EqualError(t, err, want)
		require.EqualError(t, config.Handlers.QueryChunkedData.QueryChunkedData(pluginproto.QueryChunkedDataRequest_builder{Resource: parent}.Build(), runtimeStream[pluginproto.QueryChunkedDataResponse]{ctx: t.Context()}), want)
		require.EqualError(t, config.Handlers.CallRoute.CallRoute(pluginproto.CallRouteRequest_builder{Resource: parent, Namespace: new(parent.GetNamespace())}.Build(), runtimeStream[pluginproto.CallRouteResponse]{ctx: t.Context()}), want)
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

func TestInstanceSettings(t *testing.T) {
	const ini = `[plugin.instances]
capacity = 42
idle_timeout = 10m

[plugin.instances.widgets.example.grafana.app]
idle_timeout = 0
ttl = 4m

[plugin.instances.widgets.reset-app]
capacity = 0
ttl = 0

[plugin.first-app.instances]
capacity = 8

[plugin.first-app.instances.widgets.example.grafana.app]
ttl = 7m

[plugin.second-app.instances]
capacity = 9
`
	file := filepath.Join(t.TempDir(), "custom.ini")
	require.NoError(t, os.WriteFile(file, []byte(ini), 0o600))
	t.Setenv("GF_PLUGIN_INSTANCES_CAPACITY", "21")
	t.Setenv("GF_PLUGIN_INSTANCES_WIDGETS_EXAMPLE_GRAFANA_APP_TTL", "3m")
	t.Setenv("GF_PLUGIN_INSTANCES_WIDGETS_OTHER_APP_CAPACITY", "7")
	_, snapshot, err := pluginconfig.Load[StandardConfig](pluginconfig.Sources{File: file, Args: []string{"cfg:plugin.instances.widgets.example.grafana.app.ttl=2m"}})
	require.NoError(t, err)
	release, err := settings.Install(snapshot)
	require.NoError(t, err)
	t.Cleanup(release)
	defaults := InstanceConfig{Capacity: 5, TTL: time.Hour, IdleTimeout: time.Second}
	opts := RunOpts{InstanceDefaults: defaults}
	t.Cleanup(func() { require.NoError(t, opts.Close()) })
	register := func(group string) *instanceManager {
		t.Helper()
		gr := schema.GroupResource{Resource: "widgets", Group: group}
		require.NoError(t, opts.ManageInstances(gr, func(context.Context, *pluginproto.ResourceObject) (Instance, error) { return Instance{}, nil }))
		return opts.Handlers.CallRoute.(*instanceManager)
	}
	widgets := register("example.grafana.app")
	require.Equal(t, 21, widgets.limits.Capacity)
	require.Equal(t, 2*time.Minute, widgets.limits.TTL)
	require.Zero(t, widgets.limits.IdleTimeout)
	other := register("other-app")
	require.Equal(t, 7, other.limits.Capacity)
	require.Equal(t, time.Hour, other.limits.TTL)
	require.Equal(t, 10*time.Minute, other.limits.IdleTimeout)
	reset := register("reset-app")
	require.Equal(t, 128, reset.limits.Capacity)
	require.Zero(t, reset.limits.TTL)
	require.Equal(t, defaults, opts.InstanceDefaults)
	shared := register("third-app")
	require.Equal(t, 21, shared.limits.Capacity)
	require.Equal(t, time.Hour, shared.limits.TTL)
	require.Equal(t, 10*time.Minute, shared.limits.IdleTimeout)

	for _, tc := range []struct {
		id       string
		capacity int
		ttl      time.Duration
	}{
		{"first-app", 8, 7 * time.Minute},
		{"second-app", 9, 2 * time.Minute},
		{"unrelated-app", 21, 2 * time.Minute},
	} {
		scoped := RunOpts{Manifest: sdkmanifest.PluginManifest{ID: tc.id}}
		gr := schema.GroupResource{Resource: "widgets", Group: "example.grafana.app"}
		require.NoError(t, scoped.ManageInstances(gr, func(context.Context, *pluginproto.ResourceObject) (Instance, error) { return Instance{}, nil }))
		m := scoped.Handlers.CallRoute.(*instanceManager)
		require.Equal(t, tc.capacity, m.limits.Capacity)
		require.Equal(t, tc.ttl, m.limits.TTL)
		require.Zero(t, m.limits.IdleTimeout)
		require.NoError(t, scoped.Close())
	}
}

func TestInvalidInstanceEnvironment(t *testing.T) {
	t.Setenv("GF_PLUGIN_INSTANCES_WIDGETS_EXAMPLE_APP_TTL", "-5m")
	var opts RunOpts
	err := opts.ManageInstances(schema.GroupResource{Resource: "widgets", Group: "example-app"}, func(context.Context, *pluginproto.ResourceObject) (Instance, error) { return Instance{}, nil })
	require.ErrorContains(t, err, "plugin.instances.widgets.example-app.ttl")
	require.Nil(t, opts.Close)
	require.Empty(t, opts.managedResources)
}
