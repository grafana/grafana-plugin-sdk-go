package operator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"iter"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/cache"

	"github.com/grafana/grafana-plugin-sdk-go/v3/k8s"
	"github.com/grafana/grafana-plugin-sdk-go/v3/resource"
)

const listerTestNamespace = "default"

var listerTestKind = resource.Kind{
	Schema: resource.NewSimpleSchema("example.grafana.app", "v1", &resource.UntypedObject{}, &resource.UntypedList{},
		resource.WithKind("Widget"), resource.WithPlural("widgets")),
}

func listerObj(name string) *resource.UntypedObject {
	return &resource.UntypedObject{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: listerTestNamespace}}
}

func listerNames(objs []resource.Object) []string {
	out := make([]string, len(objs))
	for i, o := range objs {
		out[i] = o.GetName()
	}
	return out
}

// listerFunc adapts a function to ResourceLister.
type listerFunc func(ctx context.Context) ([]resource.Object, string, error)

func (f listerFunc) List(ctx context.Context) ([]resource.Object, string, error) { return f(ctx) }

func staticLister(objs ...resource.Object) ResourceLister {
	return listerFunc(func(context.Context) ([]resource.Object, string, error) { return objs, "", nil })
}

// addRecordingWatcher captures every add a PeriodicInformer dispatches.
type addRecordingWatcher struct {
	mu     sync.Mutex
	adds   []resource.Object
	addErr error
}

func (w *addRecordingWatcher) Add(_ context.Context, obj resource.Object) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.adds = append(w.adds, obj)
	return w.addErr
}

func (w *addRecordingWatcher) Update(context.Context, resource.Object, resource.Object) error {
	return nil
}

func (w *addRecordingWatcher) Delete(context.Context, resource.Object) error { return nil }

// added returns the objects as delivered, for a test which reads more than their names. The slice must be read
// under the lock: passing w.adds as an argument would read the slice header before the callee could acquire it,
// racing a concurrent append.
func (w *addRecordingWatcher) added() []resource.Object {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]resource.Object(nil), w.adds...)
}

func (w *addRecordingWatcher) addedNames() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return listerNames(w.adds)
}

var _ ResourceWatcher = (*addRecordingWatcher)(nil)

func TestNewPeriodicInformer_Validation(t *testing.T) {
	_, err := NewPeriodicInformer(resource.Kind{}, staticLister(), PeriodicInformerOptions{})
	assert.Error(t, err, "an empty kind is rejected")

	_, err = NewPeriodicInformer(listerTestKind, nil, PeriodicInformerOptions{})
	assert.Error(t, err, "a nil lister is rejected")

	inf, err := NewPeriodicInformer(listerTestKind, staticLister(), PeriodicInformerOptions{})
	require.NoError(t, err)
	assert.Error(t, inf.AddEventHandler(nil))
	assert.Equal(t, listerTestKind.Schema, inf.Schema())
}

// A resync carrying whole objects to every instance, and no live channel, so only a kind which needs no live
// delivery can be served by one.
func TestPeriodicInformer_ProvidesAResyncAndNothingLive(t *testing.T) {
	inf, err := NewPeriodicInformer(listerTestKind, staticLister(), PeriodicInformerOptions{})
	require.NoError(t, err)

	provided, stated := InformerWatchOptions(inf)
	require.True(t, stated)
	assert.Equal(t, WatchOptions{
		Resync: &WatchResyncOptions{Detail: WatchDetailFullObject, Distribution: WatchDistributionAll},
	}, provided)

	assert.False(t, WatchOptions{}.SatisfiedBy(provided), "a kind which declares nothing needs the live channel")
	assert.True(t, WatchOptions{Resync: &WatchResyncOptions{}}.SatisfiedBy(provided))
	assert.True(t, WatchOptions{
		Resync: &WatchResyncOptions{Detail: WatchDetailIdentity, Distribution: WatchDistributionAll},
	}.SatisfiedBy(provided), "a kind needing less detail of the resync is served too")
	assert.True(t, WatchOptions{
		Resync: &WatchResyncOptions{Interval: time.Hour, ListPageSize: 5000},
	}.SatisfiedBy(provided), "the cadence and page size are requests, not part of the comparison")
	assert.True(t, WatchOptions{
		Resync: &WatchResyncOptions{Distribution: WatchDistributionShared},
	}.SatisfiedBy(provided), "a kind which permits the resync to be divided is served by one which divides nothing")
	assert.False(t, WatchOptions{
		Resync: &WatchResyncOptions{Distribution: WatchDistributionSharded},
	}.SatisfiedBy(provided), "every instance lists the whole kind, so the affinity sharding gives is not available")
	assert.False(t, WatchOptions{
		Live:   &WatchLiveOptions{},
		Resync: &WatchResyncOptions{},
	}.SatisfiedBy(provided), "a kind which also acts on changes needs a mechanism with a live channel")
}

func TestPeriodicListHonorsResyncIgnore(t *testing.T) {
	observed, deleting, pending := listerObj("observed"), listerObj("deleting"), listerObj("pending")
	observed.SetGeneration(2)
	deleting.SetGeneration(2)
	now := metav1.Now()
	deleting.SetDeletionTimestamp(&now)
	pending.SetGeneration(3)

	client := keyListerFallbackClient{list: func(_ context.Context, _ string, _ resource.ListOptions, into resource.ListObject) error {
		into.SetItems([]resource.Object{observed, deleting, pending})
		return nil
	}}
	for _, mechanism := range []struct {
		name  string
		build InformerMechanism
	}{
		{name: "complete LIST", build: NewPeriodicList(PeriodicListOptions{})},
		{name: "streaming LIST", build: NewStreamingPeriodicList(PeriodicListOptions{})},
	} {
		t.Run(mechanism.name, func(t *testing.T) {
			for _, handler := range []struct {
				name          string
				opinionated   bool
				disableIgnore bool
				want          []string
			}{
				{name: "plain", want: []string{"deleting", "pending"}},
				{name: "opinionated", opinionated: true, want: []string{"observed", "deleting", "pending"}},
				{name: "filter disabled", disableIgnore: true, want: []string{"observed", "deleting", "pending"}},
			} {
				t.Run(handler.name, func(t *testing.T) {
					informer, err := BuildInformer(InformerRequest{
						Kind:        listerTestKind,
						Clients:     keyListerClientGenerator{Client: client},
						Selector:    NewInformerSelector(nil, mechanism.build),
						Opinionated: handler.opinionated,
						Options: InformerOptions{
							DisableResyncIgnore: handler.disableIgnore,
							WatchNeeds: WatchOptions{Resync: &WatchResyncOptions{
								Ignore: AlreadyObserved(func(resource.Object) (int64, bool) { return 2, true }),
							}},
						},
					})
					require.NoError(t, err)
					periodic, ok := informer.(*PeriodicInformer)
					require.True(t, ok, "expected a periodic informer, got %T", informer)
					watcher := &addRecordingWatcher{}
					require.NoError(t, informer.AddEventHandler(watcher))
					require.NoError(t, periodic.sweep(t.Context()))
					require.Equal(t, handler.want, watcher.addedNames())
				})
			}
		})
	}
}

func TestPeriodicListDirectConstructionLeavesIgnoreDisabled(t *testing.T) {
	client := keyListerFallbackClient{list: func(_ context.Context, _ string, _ resource.ListOptions, into resource.ListObject) error {
		into.SetItems([]resource.Object{listerObj("needs-finalizer")})
		return nil
	}}
	informer, err := NewPeriodicList(PeriodicListOptions{}).NewInformer(listerTestKind,
		keyListerClientGenerator{Client: client}, InformerOptions{WatchNeeds: WatchOptions{Resync: &WatchResyncOptions{
			Ignore: func(resource.Object) bool { return true },
		}}})
	require.NoError(t, err)
	watcher := &addRecordingWatcher{}
	require.NoError(t, informer.AddEventHandler(watcher))
	require.NoError(t, informer.(*PeriodicInformer).sweep(t.Context()))
	require.Equal(t, []string{"needs-finalizer"}, watcher.addedNames())
}

func TestStreamingPeriodicListReportsNilItemsAndContinues(t *testing.T) {
	var typedNil *resource.UntypedObject
	client := keyListerFallbackClient{list: func(_ context.Context, _ string, _ resource.ListOptions, into resource.ListObject) error {
		into.SetItems([]resource.Object{nil, typedNil, listerObj("valid")})
		return nil
	}}
	var reported []error
	informer, err := BuildInformer(InformerRequest{
		Kind:     listerTestKind,
		Clients:  keyListerClientGenerator{Client: client},
		Selector: NewInformerSelector(nil, NewStreamingPeriodicList(PeriodicListOptions{})),
		Options: InformerOptions{
			WatchNeeds: WatchOptions{Resync: &WatchResyncOptions{Ignore: func(resource.Object) bool { return false }}},
			ErrorHandler: func(_ context.Context, err error) {
				reported = append(reported, err)
			},
		},
	})
	require.NoError(t, err)
	watcher := &addRecordingWatcher{}
	require.NoError(t, informer.AddEventHandler(watcher))
	require.NotPanics(t, func() { assert.NoError(t, informer.(*PeriodicInformer).sweep(t.Context())) })
	require.Equal(t, []error{ErrNilObject, ErrNilObject}, reported)
	require.Equal(t, []string{"valid"}, watcher.addedNames())
}

// Every pass delivers every listed object as an add, unchanged objects included: re-delivery is what re-triggers
// cadence-driven work.
func TestPeriodicInformer_ResyncsOnCadence(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		watcher := &addRecordingWatcher{}
		var calls atomic.Int64
		lister := listerFunc(func(context.Context) ([]resource.Object, string, error) {
			calls.Add(1)
			return []resource.Object{listerObj("a")}, "", nil
		})
		inf, err := NewPeriodicInformer(listerTestKind, lister, PeriodicInformerOptions{ResyncInterval: time.Minute})
		require.NoError(t, err)
		require.NoError(t, inf.AddEventHandler(watcher))

		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() { defer close(done); _ = inf.Run(ctx) }()
		defer func() { cancel(); <-done; synctest.Wait() }()

		synctest.Wait()
		require.True(t, inf.HasSynced())
		require.NoError(t, inf.HealthCheck(ctx))
		assert.Equal(t, []string{"a"}, watcher.addedNames())

		// The jitter spreads each interval by up to 10%, so sleeping past the longest possible one guarantees
		// exactly one more pass.
		time.Sleep(time.Minute + 7*time.Second)
		synctest.Wait()
		assert.Equal(t, []string{"a", "a"}, watcher.addedNames())
		assert.Equal(t, int64(2), calls.Load())
	})
}

// A failing initial list is retried, and the informer does not report synced until one succeeds.
func TestPeriodicInformer_RetriesInitialList(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		watcher := &addRecordingWatcher{}
		var calls atomic.Int64
		lister := listerFunc(func(context.Context) ([]resource.Object, string, error) {
			if calls.Add(1) < 3 {
				return nil, "", errors.New("api unavailable")
			}
			return []resource.Object{listerObj("a")}, "", nil
		})
		inf, err := NewPeriodicInformer(listerTestKind, lister, PeriodicInformerOptions{
			ResyncInterval: time.Hour,
			ErrorHandler:   func(context.Context, error) {},
		})
		require.NoError(t, err)
		require.NoError(t, inf.AddEventHandler(watcher))

		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() { defer close(done); _ = inf.Run(ctx) }()
		defer func() { cancel(); <-done; synctest.Wait() }()

		synctest.Wait()
		require.False(t, inf.HasSynced(), "must not sync while the initial list fails")
		require.Error(t, inf.HealthCheck(ctx))

		for range 5 {
			if inf.HasSynced() {
				break
			}
			time.Sleep(DefaultPeriodicRetryInterval)
			synctest.Wait()
		}
		require.True(t, inf.HasSynced())
		assert.Equal(t, []string{"a"}, watcher.addedNames())
	})
}

// A failed pass must not cost the kind a whole interval: it retries on the short one, and returns to the cadence
// once a pass succeeds.
func TestPeriodicInformer_RetriesAFailedPassOnTheShortInterval(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var calls atomic.Int64
		lister := listerFunc(func(context.Context) ([]resource.Object, string, error) {
			// The initial pass succeeds; the next two fail.
			if n := calls.Add(1); n > 1 && n < 4 {
				return nil, "", errors.New("api unavailable")
			}
			return nil, "", nil
		})
		inf, err := NewPeriodicInformer(listerTestKind, lister, PeriodicInformerOptions{
			ResyncInterval: time.Hour,
			RetryInterval:  time.Second,
			ErrorHandler:   func(context.Context, error) {},
		})
		require.NoError(t, err)

		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() { defer close(done); _ = inf.Run(ctx) }()
		defer func() { cancel(); <-done; synctest.Wait() }()

		synctest.Wait()
		require.Equal(t, int64(1), calls.Load())

		// Past the first jittered hour, plus seconds: the failed pass and its two retries all fit, which an hourly
		// retry could not.
		time.Sleep(time.Hour + 7*time.Minute + 5*time.Second)
		synctest.Wait()
		require.Equal(t, int64(4), calls.Load(), "retried on the short interval until one succeeded")

		// Back to the cadence once a pass succeeds: nothing more for the rest of the hour.
		time.Sleep(30 * time.Minute)
		synctest.Wait()
		assert.Equal(t, int64(4), calls.Load())
	})
}

// Handlers slower than the cadence must not accumulate a backlog: a pass waits for the last one's deliveries to

func TestPeriodicInformerWaitsForHandlerBeforeNextSweep(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		var calls atomic.Int64
		var handlerErr error
		informer, err := NewPeriodicInformer(listerTestKind, listerFunc(func(context.Context) ([]resource.Object, string, error) {
			calls.Add(1)
			return []resource.Object{listerObj("a")}, "", nil
		}), PeriodicInformerOptions{
			ResyncInterval: time.Minute,
			EventTimeout:   2 * time.Minute,
			ErrorHandler:   func(_ context.Context, err error) { handlerErr = err },
		})
		require.NoError(t, err)
		require.NoError(t, informer.AddEventHandler(&SimpleWatcher{AddFunc: func(ctx context.Context, _ resource.Object) error {
			<-ctx.Done()
			return ctx.Err()
		}}))
		go func() { _ = informer.Run(ctx) }()
		time.Sleep(90 * time.Second)
		synctest.Wait()
		require.Equal(t, int64(1), calls.Load())
		require.False(t, informer.HasSynced())
		time.Sleep(30 * time.Second)
		synctest.Wait()
		require.ErrorIs(t, handlerErr, context.DeadlineExceeded)
		require.True(t, informer.HasSynced())
		require.Equal(t, int64(1), calls.Load())
		time.Sleep(67 * time.Second)
		synctest.Wait()
		require.Equal(t, int64(2), calls.Load())
	})
}

func TestPeriodicInformerControllerRetriesWithFreshTimeout(t *testing.T) {
	for _, name := range []string{"watcher error", "reconciler error", "requeue"} {
		t.Run(name, func(t *testing.T) {
			runCtx, stop := context.WithCancel(t.Context())
			defer stop()
			const timeout = time.Second
			informer, err := NewPeriodicInformer(listerTestKind, staticLister(listerObj("item")), PeriodicInformerOptions{EventTimeout: timeout})
			require.NoError(t, err)
			controller := NewInformerController(InformerControllerConfig{})
			const key = "widget"
			require.NoError(t, controller.AddInformer(informer, key))

			var attempts []context.Context
			var attemptErrors []error
			record := func(ctx context.Context) error {
				attempts = append(attempts, ctx)
				attemptErrors = append(attemptErrors, ctx.Err())
				if len(attempts) == 1 && name != "requeue" {
					return errors.New("retry requested")
				}
				return nil
			}
			if name == "watcher error" {
				require.NoError(t, controller.AddWatcher(&SimpleWatcher{AddFunc: func(ctx context.Context, _ resource.Object) error {
					return record(ctx)
				}}, key))
			} else {
				require.NoError(t, controller.AddReconciler(&SimpleReconciler{ReconcileFunc: func(ctx context.Context, _ ReconcileRequest) (ReconcileResult, error) {
					err := record(ctx)
					if len(attempts) == 1 && name == "requeue" {
						return ReconcileResult{RequeueAfter: new(time.Second)}, nil
					}
					return ReconcileResult{}, err
				}}, key))
			}

			require.NoError(t, informer.sweep(runCtx))
			require.Len(t, attempts, 1)
			require.ErrorIs(t, attempts[0].Err(), context.Canceled)
			keys := controller.toRetry.Keys()
			require.Len(t, keys, 1)
			var retry retryInfo
			controller.toRetry.RemoveItems(keys[0], func(item retryInfo) bool {
				retry = item
				return true
			}, 1)
			_, err = retry.retryFunc()
			require.NoError(t, err)
			require.Len(t, attempts, 2)
			require.NoError(t, attemptErrors[1])
			retryDeadline, ok := attempts[1].Deadline()
			require.True(t, ok)
			originalDeadline, _ := attempts[0].Deadline()
			require.True(t, retryDeadline.After(originalDeadline))
			// Shutdown also cancels any later attempt.
			stop()
			_, err = retry.retryFunc()
			require.ErrorIs(t, err, context.Canceled)
			require.Len(t, attempts, 2)
		})
	}
}

func TestPeriodicListThroughRESTClient(t *testing.T) {
	const namespace = "default"
	kind := resource.Kind{
		Schema: resource.NewSimpleSchema("example.grafana.app", "v1", &resource.UntypedObject{}, &resource.UntypedList{},
			resource.WithKind("Widget"), resource.WithPlural("widgets")),
		Codecs: map[resource.KindEncoding]resource.Codec{resource.KindEncodingJSON: resource.NewJSONCodec()},
	}
	newItem := func(name, body string) *resource.UntypedObject {
		obj := &resource.UntypedObject{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: namespace}}
		obj.SetGroupVersionKind(kind.GroupVersionKind())
		obj.Spec = map[string]any{"body": body}
		return obj
	}
	first, second := newItem("first", "initial"), newItem("second", "initial")
	updated, added := newItem("first", "updated"), newItem("third", "new")
	server := newPeriodicListTestServer(t, kind)
	server.setList("20", first, second)
	keys := NewPeriodicKeysList(func(resource.Kind, ClientListerOptions) (ResourceKeyLister, error) {
		return nil, errors.New("full-object needs selected the keys-only lister")
	}, PeriodicListOptions{})
	informer, err := BuildInformer(InformerRequest{
		Kind:     kind,
		Clients:  k8s.NewClientRegistry(rest.Config{Host: server.URL, Transport: server.Client().Transport}, k8s.DefaultClientConfig()),
		Supplier: NewSelectingInformerSupplier(nil, keys, NewPeriodicList(PeriodicListOptions{})),
		Options: InformerOptions{
			ListWatchOptions: ListWatchOptions{Namespace: namespace, LabelFilters: []string{"app=test"}},
			WatchNeeds: WatchOptions{Resync: &WatchResyncOptions{
				Detail: WatchDetailFullObject, Interval: 20 * time.Millisecond, ListPageSize: 1,
			}},
			ErrorHandler: func(_ context.Context, err error) { t.Errorf("periodic LIST failed: %v", err) },
		},
	})
	require.NoError(t, err)

	deliveries := make(chan resource.Object)
	resume := make(chan struct{}, 1)
	require.NoError(t, informer.AddEventHandler(&SimpleWatcher{
		AddFunc: func(ctx context.Context, obj resource.Object) error {
			select {
			case deliveries <- obj:
			case <-ctx.Done():
				return nil
			}
			select {
			case <-resume:
			case <-ctx.Done():
			}
			return nil
		},
	}))
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	done := make(chan error, 1)
	go func() { done <- informer.Run(ctx) }()
	defer func() {
		cancel()
		assert.NoError(t, <-done)
	}()

	expectDelivery := func(want *resource.UntypedObject) {
		t.Helper()
		select {
		case got := <-deliveries:
			full, ok := got.(*resource.UntypedObject)
			require.True(t, ok, "expected the kind's full object, got %T", got)
			require.Equal(t, want.GetName(), full.GetName())
			require.Equal(t, want.GetNamespace(), full.GetNamespace())
			require.Equal(t, want.Spec, full.Spec)
		case <-ctx.Done():
			t.Fatalf("timed out waiting for %s", want.GetName())
		}
	}
	expectedRequests := []periodicListRequest{
		{method: http.MethodGet, path: "/apis/example.grafana.app/v1/namespaces/default/widgets", selector: "app=test", limit: "1"},
		{method: http.MethodGet, path: "/apis/example.grafana.app/v1/namespaces/default/widgets", selector: "app=test", limit: "1", token: "1"},
	}
	expectDelivery(first)
	require.Equal(t, expectedRequests, server.takeRequests(), "read both pages before the first delivery")
	resume <- struct{}{}
	expectDelivery(second)

	// Change the data before the current sweep can finish.
	server.setList("30", updated, added)
	resume <- struct{}{}
	expectDelivery(updated)
	require.Equal(t, expectedRequests, server.takeRequests(), "start the next sweep with a fresh continue token")
	resume <- struct{}{}
	expectDelivery(added)
}

func TestStreamingPeriodicListRetriesFromFirstPage(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		first, second := listerObj("first"), listerObj("second")
		created := metav1.NewTime(time.Unix(123, 0))
		first.SetCreationTimestamp(created)
		first.Spec = map[string]any{"body": "from LIST"}
		pageError := errors.New("second page failed")
		var mu sync.Mutex
		var tokens []string
		var additions []string
		var reported error
		readState := func() ([]string, []string, error) {
			mu.Lock()
			defer mu.Unlock()
			return slices.Clone(tokens), slices.Clone(additions), reported
		}
		client := keyListerFallbackClient{list: func(_ context.Context, _ string, opts resource.ListOptions, into resource.ListObject) error {
			mu.Lock()
			defer mu.Unlock()
			tokens = append(tokens, opts.Continue)
			if opts.Continue == "" {
				into.SetItems([]resource.Object{first})
				into.SetContinue("page-2")
				return nil
			}
			assert.Equal(t, "page-2", opts.Continue)
			if len(tokens) == 2 {
				return pageError
			}
			into.SetItems([]resource.Object{second})
			return nil
		}}
		retry := time.Second
		informer, err := BuildInformer(InformerRequest{
			Kind:     listerTestKind,
			Clients:  keyListerClientGenerator{Client: client},
			Selector: NewInformerSelector(nil, NewStreamingPeriodicList(PeriodicListOptions{RetryInterval: retry})),
			Options: InformerOptions{
				WatchNeeds: WatchOptions{Resync: &WatchResyncOptions{Detail: WatchDetailFullObject}},
				ErrorHandler: func(_ context.Context, err error) {
					mu.Lock()
					defer mu.Unlock()
					reported = err
				},
			},
		})
		require.NoError(t, err)
		periodic, ok := informer.(*PeriodicInformer)
		require.True(t, ok, "expected a periodic informer, got %T", informer)

		releaseFirst, releaseLast := make(chan struct{}), make(chan struct{})
		require.NoError(t, informer.AddEventHandler(&SimpleWatcher{AddFunc: func(ctx context.Context, obj resource.Object) error {
			mu.Lock()
			additions = append(additions, obj.GetName())
			mu.Unlock()
			release := releaseLast
			if obj.GetName() == "first" {
				assert.Equal(t, created, obj.GetCreationTimestamp())
				assert.Equal(t, map[string]any{"body": "from LIST"}, obj.GetSpec())
				release = releaseFirst
			}
			select {
			case <-release:
			case <-ctx.Done():
			}
			return nil
		}}))
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan error, 1)
		go func() { done <- informer.Run(ctx) }()
		defer func() {
			cancel()
			assert.NoError(t, <-done)
		}()
		synctest.Wait()
		requested, delivered, _ := readState()
		require.Equal(t, []string{"first"}, delivered)
		require.Equal(t, []string{""}, requested, "page two waits for the first handler to return")
		close(releaseFirst)
		synctest.Wait()
		_, firstAttempt, firstError := readState()
		require.ErrorIs(t, firstError, pageError)
		require.Equal(t, []string{"first"}, firstAttempt)
		require.False(t, periodic.HasSynced())

		time.Sleep(retry + retry/10)
		synctest.Wait()
		requested, delivered, _ = readState()
		require.Equal(t, []string{"", "page-2", "", "page-2"}, requested)
		require.Equal(t, []string{"first", "first", "second"}, delivered)
		require.False(t, periodic.HasSynced(), "the last page is still being dispatched")
		close(releaseLast)
		synctest.Wait()
		require.True(t, periodic.HasSynced())
	})
}

type periodicListRequest struct {
	method, path, selector, limit, token string
}

type periodicListTestServer struct {
	*httptest.Server
	mu       sync.Mutex
	version  string
	items    []resource.Object
	requests []periodicListRequest
}

func newPeriodicListTestServer(t *testing.T, kind resource.Kind) *periodicListTestServer {
	t.Helper()
	server := &periodicListTestServer{}
	server.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		req := periodicListRequest{
			method: r.Method, path: r.URL.Path, selector: query.Get("labelSelector"),
			limit: query.Get("limit"), token: query.Get("continue"),
		}
		server.mu.Lock()
		defer server.mu.Unlock()
		server.requests = append(server.requests, req)
		limit, err := strconv.Atoi(req.limit)
		if err != nil || limit <= 0 {
			http.Error(w, "expected a positive page size", http.StatusBadRequest)
			return
		}
		start := 0
		if req.token != "" {
			start, err = strconv.Atoi(req.token)
			if err != nil || start < 0 || start >= len(server.items) {
				http.Error(w, "invalid continue token", http.StatusBadRequest)
				return
			}
		}
		end := start + min(limit, len(server.items)-start)
		page := &resource.UntypedList{
			TypeMeta: metav1.TypeMeta{APIVersion: kind.GroupVersionKind().GroupVersion().String(), Kind: kind.Kind() + "List"},
			ListMeta: metav1.ListMeta{ResourceVersion: server.version},
			Items:    server.items[start:end],
		}
		if end < len(server.items) {
			page.Continue = strconv.Itoa(end)
		}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(page); err != nil && r.Context().Err() == nil {
			t.Errorf("encode LIST page: %v", err)
		}
	}))
	t.Cleanup(server.Close)
	t.Cleanup(server.Client().CloseIdleConnections)
	return server
}

func (s *periodicListTestServer) setList(version string, items ...resource.Object) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.version, s.items = version, items
}

func (s *periodicListTestServer) takeRequests() []periodicListRequest {
	s.mu.Lock()
	defer s.mu.Unlock()
	requests := s.requests
	s.requests = nil
	return requests
}

func TestPeriodicKeysListSelectionAndDelivery(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const interval, retry = time.Minute, 20 * time.Second
		const pageSize = 1
		query := ListWatchOptions{Namespace: listerTestNamespace, LabelFilters: []string{"app=test"}}
		first := ResourceKey{Namespace: query.Namespace, Name: "key-first", ResourceVersion: "15"}
		second := ResourceKey{Namespace: query.Namespace, Name: "key-second", ResourceVersion: "16"}
		changed := ResourceKey{Namespace: query.Namespace, Name: "key-third", ResourceVersion: "17"}
		created := metav1.NewTime(time.Unix(123, 0))
		fullFirst, fullSecond := listerObj("full-first"), listerObj("full-second")
		fullFirst.SetResourceVersion("18")
		fullSecond.SetResourceVersion("19")
		for _, obj := range []*resource.UntypedObject{fullFirst, fullSecond} {
			obj.SetCreationTimestamp(created)
			obj.Spec = map[string]any{"body": "from LIST"}
		}
		fixture := &periodicKeysFixture{}
		fixture.setKeys([]ResourceKey{first, second}, nil)
		client := keyListerFallbackClient{list: func(_ context.Context, namespace string, opts resource.ListOptions, into resource.ListObject) error {
			assert.Equal(t, query.Namespace, namespace)
			assert.Equal(t, query.LabelFilters, opts.LabelFilters)
			assert.Equal(t, pageSize, opts.Limit)
			fixture.mu.Lock()
			defer fixture.mu.Unlock()
			fixture.sweep.fullPages = append(fixture.sweep.fullPages, opts.Continue)
			switch opts.Continue {
			case "":
				into.SetItems([]resource.Object{fullFirst})
				into.SetContinue("page-2")
			case "page-2":
				into.SetItems([]resource.Object{fullSecond})
			default:
				return fmt.Errorf("unexpected continue token %q", opts.Continue)
			}
			return nil
		}}
		factory := func(kind resource.Kind, opts ClientListerOptions) (ResourceKeyLister, error) {
			require.Equal(t, listerTestKind, kind)
			require.Equal(t, ClientListerOptions{ListWatchOptions: query, PageSize: pageSize}, opts)
			return keyListFunc(fixture.listKeys), nil
		}
		defaults := PeriodicListOptions{RetryInterval: retry}
		informer, err := BuildInformer(InformerRequest{
			Kind:    listerTestKind,
			Clients: keyListerClientGenerator{Client: client},
			Supplier: NewSelectingInformerSupplier(nil,
				NewPeriodicKeysList(factory, defaults), NewPeriodicList(defaults)),
			Options: InformerOptions{
				ListWatchOptions: query,
				WatchNeeds: WatchOptions{Resync: &WatchResyncOptions{
					Detail: WatchDetailIdentity, Interval: interval, ListPageSize: pageSize,
					Ignore: func(resource.Object) bool { return true },
				}},
				ErrorHandler: func(_ context.Context, err error) {
					fixture.mu.Lock()
					defer fixture.mu.Unlock()
					fixture.sweep.err = err
				},
			},
		})
		require.NoError(t, err)

		source := NewDeltaSource(informer)
		registration, err := source.AddEventHandler(cache.ResourceEventHandlerDetailedFuncs{
			AddFunc: func(raw any, initial bool) {
				obj, ok := raw.(*resource.UntypedObject)
				if !assert.True(t, ok, "expected the kind's object, got %T", raw) {
					return
				}
				assert.Equal(t, query.Namespace, obj.GetNamespace())
				assert.Empty(t, obj.Spec)
				fixture.mu.Lock()
				defer fixture.mu.Unlock()
				if len(fixture.sweep.fullPages) > 0 {
					assert.Equal(t, []string{"", "page-2"}, fixture.sweep.fullPages, "both pages must be read before dispatch")
				}
				fixture.sweep.additions = append(fixture.sweep.additions, periodicAddition{
					name: obj.GetName(), version: obj.GetResourceVersion(), created: obj.GetCreationTimestamp(), initial: initial,
				})
			},
			UpdateFunc: func(_, _ any) { t.Error("unexpected update during periodic LIST") },
			DeleteFunc: func(_ any) { t.Error("unexpected delete during periodic LIST") },
		})
		require.NoError(t, err)
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan error, 1)
		go func() { done <- source.RunWithContext(ctx) }()
		defer func() {
			cancel()
			assert.NoError(t, <-done)
		}()

		require.Equal(t, periodicSweep{keysRequests: 1, additions: []periodicAddition{
			{name: "key-first", version: "15", initial: true},
			{name: "key-second", version: "16", initial: true},
		}}, fixture.takeSweep())
		require.True(t, registration.HasSynced())

		fixture.setKeys([]ResourceKey{first, changed}, nil)
		// Each interval may be jittered by up to 10 percent.
		time.Sleep(interval + interval/10)
		require.Equal(t, periodicSweep{keysRequests: 1, additions: []periodicAddition{
			{name: "key-first", version: "15"},
			{name: "key-third", version: "17"},
		}}, fixture.takeSweep())

		pageError := errors.New("second keys page failed")
		fixture.setKeys([]ResourceKey{first}, pageError)
		time.Sleep(interval + interval/10)
		failed := fixture.takeSweep()
		require.ErrorIs(t, failed.err, pageError)
		require.Equal(t, 1, failed.keysRequests)
		require.Empty(t, failed.additions, "a failed later page must not dispatch")
		require.Empty(t, failed.fullPages, "an ordinary failure must not fall back")

		fixture.setKeys(nil, fmt.Errorf("keys route: %w", ErrProjectionUnsupported))
		time.Sleep(retry + retry/10)
		require.Equal(t, periodicSweep{
			keysRequests: 1,
			fullPages:    []string{"", "page-2"},
			additions: []periodicAddition{
				{name: "full-first", version: "18", created: created},
				{name: "full-second", version: "19", created: created},
			},
		}, fixture.takeSweep(), "unsupported projection uses the paginated fallback")
	})
}

type periodicAddition struct {
	name, version string
	created       metav1.Time
	initial       bool
}

type periodicSweep struct {
	keysRequests int
	fullPages    []string
	additions    []periodicAddition
	err          error
}

type periodicKeysFixture struct {
	mu      sync.Mutex
	keys    []ResourceKey
	keysErr error
	sweep   periodicSweep
}

func (f *periodicKeysFixture) setKeys(keys []ResourceKey, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.keys, f.keysErr = keys, err
}

func (f *periodicKeysFixture) takeSweep() periodicSweep {
	synctest.Wait()
	f.mu.Lock()
	defer f.mu.Unlock()
	sweep := f.sweep
	f.sweep = periodicSweep{}
	return sweep
}

func (f *periodicKeysFixture) listKeys(_ context.Context) (string, iter.Seq2[ResourceKey, error]) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sweep.keysRequests++
	keys, err := f.keys, f.keysErr
	return "20", func(yield func(ResourceKey, error) bool) {
		for _, key := range keys {
			if !yield(key, nil) {
				return
			}
		}
		if err != nil {
			yield(ResourceKey{}, err)
		}
	}
}
