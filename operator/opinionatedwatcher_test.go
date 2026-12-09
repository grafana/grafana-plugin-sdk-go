package operator

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"

	"github.com/grafana/grafana-plugin-sdk-go/v3/resource"
)

func TestNewOpinionatedWatcher(t *testing.T) {
	ex := &resource.TypedSpecObject[string]{}
	schema := resource.NewSimpleSchema("group", "version", ex, &resource.TypedList[*resource.TypedSpecObject[string]]{}, resource.WithKind("my-crd"))
	client := &mockPatchClient{}

	t.Run("nil args", func(t *testing.T) {
		o, err := NewOpinionatedWatcher(nil, nil, OpinionatedWatcherConfig{})
		assert.Nil(t, o)
		assert.Equal(t, fmt.Errorf("schema cannot be nil"), err)

		o, err = NewOpinionatedWatcher(schema, nil, OpinionatedWatcherConfig{})
		assert.Nil(t, o)
		assert.Equal(t, fmt.Errorf("client cannot be nil"), err)
	})

	t.Run("success", func(t *testing.T) {
		o, err := NewOpinionatedWatcher(schema, client, OpinionatedWatcherConfig{})
		assert.NoError(t, err)
		assert.NotNil(t, o)
		assert.Equal(t, "operator.version.my-crd.group", o.finalizer)
	})

	t.Run("success with custom finalizer", func(t *testing.T) {
		finalizer := "custom-finalizer"
		o, err := NewOpinionatedWatcher(schema, client, OpinionatedWatcherConfig{
			Finalizer: func(_ resource.Schema) string {
				return finalizer
			}})
		assert.NoError(t, err)
		assert.NotNil(t, o)
		assert.Equal(t, finalizer, o.finalizer)
	})

	t.Run("finalizer too long", func(t *testing.T) {
		finalizer := "abcdefghijklmnopqrstuvwxyz0123456789abcdefghijklmnopqrstuvwxyz0123456789"
		o, err := NewOpinionatedWatcher(schema, client, OpinionatedWatcherConfig{
			Finalizer: func(_ resource.Schema) string {
				return finalizer
			}})
		assert.Equal(t, fmt.Errorf("finalizer length cannot exceed 63 chars: %s", finalizer), err)
		assert.Nil(t, o)
	})
}

func TestOpinionatedWatcher_Wrap(t *testing.T) {
	simple := &SimpleWatcher{}
	simple.AddFunc = func(ctx context.Context, object resource.Object) error {
		fmt.Println("add")
		return nil
	}
	simple.UpdateFunc = func(ctx context.Context, object resource.Object, object2 resource.Object) error {
		fmt.Println("update")
		return nil
	}
	simple.DeleteFunc = func(ctx context.Context, object resource.Object) error {
		fmt.Println("delete")
		return nil
	}

	t.Run("nil watcher", func(t *testing.T) {
		w, err := NewOpinionatedWatcher(resource.NewSimpleSchema("", "", &resource.TypedSpecObject[string]{}, &resource.TypedList[*resource.TypedSpecObject[string]]{}), &mockPatchClient{}, OpinionatedWatcherConfig{})
		assert.Nil(t, err)
		w.Wrap(nil, false)
		assert.Nil(t, w.AddFunc)
		assert.Nil(t, w.UpdateFunc)
		assert.Nil(t, w.DeleteFunc)
		assert.Nil(t, w.SyncFunc)
	})

	t.Run("syncToAdd=false", func(t *testing.T) {
		w, err := NewOpinionatedWatcher(resource.NewSimpleSchema("", "", &resource.TypedSpecObject[string]{}, &resource.TypedList[*resource.TypedSpecObject[string]]{}), &mockPatchClient{}, OpinionatedWatcherConfig{})
		assert.Nil(t, err)
		w.Wrap(simple, false)
		assert.NotNil(t, w.AddFunc)
		assert.NotNil(t, w.UpdateFunc)
		assert.NotNil(t, w.DeleteFunc)
		assert.Nil(t, w.SyncFunc)
	})

	t.Run("syncToAdd=true", func(t *testing.T) {
		w, err := NewOpinionatedWatcher(resource.NewSimpleSchema("", "", &resource.TypedSpecObject[string]{}, &resource.TypedList[*resource.TypedSpecObject[string]]{}), &mockPatchClient{}, OpinionatedWatcherConfig{})
		assert.Nil(t, err)
		w.Wrap(simple, true)
		assert.NotNil(t, w.AddFunc)
		assert.NotNil(t, w.UpdateFunc)
		assert.NotNil(t, w.DeleteFunc)
		assert.NotNil(t, w.SyncFunc)
	})
}

type metricsSimpleWatcher struct {
	SimpleWatcher
	collectors []prometheus.Collector
}

func (m *metricsSimpleWatcher) PrometheusCollectors() []prometheus.Collector {
	return m.collectors
}

func TestOpinionatedWatcher_RegisterMetricsCollectors(t *testing.T) {
	t.Run("register collectors directly", func(t *testing.T) {
		w, err := NewOpinionatedWatcher(resource.NewSimpleSchema("", "", &resource.TypedSpecObject[string]{}, &resource.TypedList[*resource.TypedSpecObject[string]]{}), &mockPatchClient{}, OpinionatedWatcherConfig{})
		require.NoError(t, err)

		c1 := prometheus.NewCounter(prometheus.CounterOpts{Name: "test_counter_1", Help: "test"})
		c2 := prometheus.NewGauge(prometheus.GaugeOpts{Name: "test_gauge_1", Help: "test"})

		w.RegisterMetricsCollectors(c1, c2)

		collectors := w.PrometheusCollectors()
		assert.Len(t, collectors, 2)
		assert.Contains(t, collectors, c1)
		assert.Contains(t, collectors, c2)
	})

	t.Run("additive calls", func(t *testing.T) {
		w, err := NewOpinionatedWatcher(resource.NewSimpleSchema("", "", &resource.TypedSpecObject[string]{}, &resource.TypedList[*resource.TypedSpecObject[string]]{}), &mockPatchClient{}, OpinionatedWatcherConfig{})
		require.NoError(t, err)

		c1 := prometheus.NewCounter(prometheus.CounterOpts{Name: "test_counter_2", Help: "test"})
		c2 := prometheus.NewGauge(prometheus.GaugeOpts{Name: "test_gauge_2", Help: "test"})

		w.RegisterMetricsCollectors(c1)
		w.RegisterMetricsCollectors(c2)

		collectors := w.PrometheusCollectors()
		assert.Len(t, collectors, 2)
		assert.Contains(t, collectors, c1)
		assert.Contains(t, collectors, c2)
	})

	t.Run("combined with Wrap", func(t *testing.T) {
		w, err := NewOpinionatedWatcher(resource.NewSimpleSchema("", "", &resource.TypedSpecObject[string]{}, &resource.TypedList[*resource.TypedSpecObject[string]]{}), &mockPatchClient{}, OpinionatedWatcherConfig{})
		require.NoError(t, err)

		wrapperCollector := prometheus.NewCounter(prometheus.CounterOpts{Name: "wrapper_counter", Help: "test"})
		watcher := &metricsSimpleWatcher{
			collectors: []prometheus.Collector{wrapperCollector},
		}
		w.Wrap(watcher, false)

		directCollector := prometheus.NewGauge(prometheus.GaugeOpts{Name: "direct_gauge", Help: "test"})
		w.RegisterMetricsCollectors(directCollector)

		collectors := w.PrometheusCollectors()
		assert.Len(t, collectors, 2)
		assert.Contains(t, collectors, wrapperCollector)
		assert.Contains(t, collectors, directCollector)
	})

	t.Run("no-op with no arguments", func(t *testing.T) {
		w, err := NewOpinionatedWatcher(resource.NewSimpleSchema("", "", &resource.TypedSpecObject[string]{}, &resource.TypedList[*resource.TypedSpecObject[string]]{}), &mockPatchClient{}, OpinionatedWatcherConfig{})
		require.NoError(t, err)

		w.RegisterMetricsCollectors()

		collectors := w.PrometheusCollectors()
		assert.Empty(t, collectors)
	})
}

func TestOpinionatedWatcher_Add(t *testing.T) {
	ex := &resource.TypedSpecObject[string]{}
	schema := resource.NewSimpleSchema("group", "version", ex, &resource.TypedList[*resource.TypedSpecObject[string]]{})
	client := &mockPatchClient{}
	o, err := NewOpinionatedWatcher(schema, client, OpinionatedWatcherConfig{})
	assert.Nil(t, err)

	t.Run("nil object", func(t *testing.T) {
		err := o.Add(context.TODO(), nil)
		assert.Equal(t, fmt.Errorf("object cannot be nil"), err)
	})

	t.Run("deleted, pending us, patch error", func(t *testing.T) {
		obj := schema.ZeroValue()
		dt := metav1.NewTime(time.Time{})
		obj.SetDeletionTimestamp(&dt)
		obj.SetFinalizers([]string{o.finalizer})
		patchErr := fmt.Errorf("I AM ERROR")
		client.PatchIntoFunc = func(ctx context.Context, identifier resource.Identifier, request resource.PatchRequest, options resource.PatchOptions, object resource.Object) error {
			assert.Equal(t, resource.PatchOpReplace, request.Operations[0].Operation)
			return patchErr
		}
		err := o.Add(context.TODO(), obj)
		expectedErr := NewFinalizerOperationError(patchErr, resource.PatchRequest{Operations: []resource.PatchOperation{{Path: "/metadata/finalizers", Operation: resource.PatchOpReplace, Value: []string{}}, {Path: "/metadata/resourceVersion", Operation: resource.PatchOpReplace, Value: obj.GetResourceVersion()}}})
		assert.Equal(t, expectedErr, err)
	})

	t.Run("deleted, pending us, delete error", func(t *testing.T) {
		obj := schema.ZeroValue()
		dt := metav1.NewTime(time.Time{})
		obj.SetDeletionTimestamp(&dt)
		obj.SetFinalizers([]string{o.finalizer})
		client.PatchIntoFunc = func(ctx context.Context, identifier resource.Identifier, request resource.PatchRequest, options resource.PatchOptions, object resource.Object) error {
			assert.Fail(t, "patch should not be called if delete call fails")
			return nil
		}
		deleteErr := fmt.Errorf("JE SUIS ERROR")
		o.DeleteFunc = func(c context.Context, object resource.Object) error {
			assert.Equal(t, obj, object)
			return deleteErr
		}
		err := o.Add(context.TODO(), obj)
		assert.Equal(t, deleteErr, err)
	})

	t.Run("deleted, in-progress add, delete error", func(t *testing.T) {
		obj := schema.ZeroValue()
		dt := metav1.NewTime(time.Time{})
		obj.SetDeletionTimestamp(&dt)
		obj.SetFinalizers([]string{o.addPendingFinalizer})
		client.PatchIntoFunc = func(ctx context.Context, identifier resource.Identifier, request resource.PatchRequest, options resource.PatchOptions, object resource.Object) error {
			assert.Fail(t, "patch should not be called if delete call fails")
			return nil
		}
		deleteErr := fmt.Errorf("JE SUIS ERROR")
		o.DeleteFunc = func(c context.Context, object resource.Object) error {
			assert.Equal(t, obj, object)
			return deleteErr
		}
		err := o.Add(context.TODO(), obj)
		assert.Equal(t, deleteErr, err)
	})

	t.Run("deleted, pending us, success", func(t *testing.T) {
		obj := schema.ZeroValue()
		dt := metav1.NewTime(time.Time{})
		obj.SetDeletionTimestamp(&dt)
		obj.SetFinalizers([]string{o.finalizer})
		client.PatchIntoFunc = func(ctx context.Context, identifier resource.Identifier, request resource.PatchRequest, options resource.PatchOptions, object resource.Object) error {
			return nil
		}
		o.DeleteFunc = func(c context.Context, object resource.Object) error {
			assert.Equal(t, obj, object)
			return nil
		}
		err := o.Add(context.TODO(), obj)
		assert.Nil(t, err)
	})

	t.Run("deleted, in-progress add, success", func(t *testing.T) {
		obj := schema.ZeroValue()
		dt := metav1.NewTime(time.Time{})
		obj.SetDeletionTimestamp(&dt)
		obj.SetFinalizers([]string{o.addPendingFinalizer})
		client.PatchIntoFunc = func(ctx context.Context, identifier resource.Identifier, request resource.PatchRequest, options resource.PatchOptions, object resource.Object) error {
			return nil
		}
		o.DeleteFunc = func(c context.Context, object resource.Object) error {
			assert.Equal(t, obj, object)
			return nil
		}
		err := o.Add(context.TODO(), obj)
		assert.Nil(t, err)
	})

	t.Run("deleted, not waiting on us", func(t *testing.T) {
		obj := schema.ZeroValue()
		dt := metav1.NewTime(time.Time{})
		obj.SetDeletionTimestamp(&dt)
		obj.SetFinalizers([]string{o.finalizer + "_not"})
		client.PatchIntoFunc = func(ctx context.Context, identifier resource.Identifier, request resource.PatchRequest, options resource.PatchOptions, object resource.Object) error {
			assert.Fail(t, "patch should not be called, our finalizer isn't in the list")
			return nil
		}
		o.DeleteFunc = func(c context.Context, object resource.Object) error {
			assert.Fail(t, "delete should not be called, our finalizer isn't in the list")
			return nil
		}
		err := o.Add(context.TODO(), obj)
		assert.Nil(t, err)
	})

	t.Run("sync", func(t *testing.T) {
		obj := schema.ZeroValue()
		obj.SetFinalizers([]string{o.finalizer})
		client.PatchIntoFunc = func(ctx context.Context, identifier resource.Identifier, request resource.PatchRequest, options resource.PatchOptions, object resource.Object) error {
			assert.Fail(t, "patch should not be called, our finalizer isn't in the list")
			return nil
		}
		o.DeleteFunc = func(c context.Context, object resource.Object) error {
			assert.Fail(t, "delete should not be called, the object isn't deleted")
			return nil
		}
		o.AddFunc = func(c context.Context, object resource.Object) error {
			assert.Fail(t, "add should not be called, the object is not new (already has our finalizer)")
			return nil
		}
		syncErr := fmt.Errorf("I AM ERROR")
		o.SyncFunc = func(ctx context.Context, object resource.Object) error {
			return syncErr
		}
		err := o.Add(context.TODO(), obj)
		assert.Equal(t, syncErr, err)
	})

	t.Run("add error", func(t *testing.T) {
		obj := schema.ZeroValue()
		client.PatchIntoFunc = func(ctx context.Context, identifier resource.Identifier, request resource.PatchRequest, options resource.PatchOptions, object resource.Object) error {
			// Patch should be for the WIP finalizer, not the real one
			assert.Equal(t, []string{o.addPendingFinalizer}, request.Operations[0].Value)
			return nil
		}
		addErr := fmt.Errorf("ICH BIN ERROR")
		o.AddFunc = func(c context.Context, object resource.Object) error {
			return addErr
		}
		err := o.Add(context.TODO(), obj)
		assert.Equal(t, addErr, err)
	})

	t.Run("add finalizer patch error", func(t *testing.T) {
		obj := schema.ZeroValue()
		patchErr := fmt.Errorf("SOY ERROR")
		client.PatchIntoFunc = func(ctx context.Context, identifier resource.Identifier, request resource.PatchRequest, options resource.PatchOptions, object resource.Object) error {
			return patchErr
		}
		o.AddFunc = func(c context.Context, object resource.Object) error {
			return fmt.Errorf("should not be called")
		}
		err := o.Add(context.TODO(), obj)
		assert.Contains(t, err.Error(), patchErr.Error())
	})

	t.Run("add finalizer patch RV mismatch", func(t *testing.T) {
		obj := schema.ZeroValue()
		attempts := 0
		client.PatchIntoFunc = func(ctx context.Context, identifier resource.Identifier, request resource.PatchRequest, options resource.PatchOptions, object resource.Object) error {
			attempts++
			if attempts <= 2 {
				return &apierrors.StatusError{
					ErrStatus: metav1.Status{
						Code: http.StatusConflict,
					},
				}
			}
			return nil
		}
		client.GetIntoFunc = func(ctx context.Context, i resource.Identifier, o resource.Object) error {
			o.SetResourceVersion(strconv.Itoa(attempts))
			return nil
		}
		addCalled := false
		o.AddFunc = func(c context.Context, object resource.Object) error {
			addCalled = true
			return nil
		}
		err := o.Add(context.TODO(), obj)
		assert.NoError(t, err)
		assert.Equal(t, 4, attempts)                   // 3 attempts for the WIP finalizer, then 1 for the final finalizer
		assert.Equal(t, "2", obj.GetResourceVersion()) // After the second attempt, we don't call GetInto anymore because the patch isn't rejected
		assert.True(t, addCalled)
	})

	t.Run("add finalizer, second patch error", func(t *testing.T) {
		obj := schema.ZeroValue()
		patchErr := fmt.Errorf("SOY ERROR")
		client.PatchIntoFunc = func(ctx context.Context, identifier resource.Identifier, request resource.PatchRequest, options resource.PatchOptions, object resource.Object) error {
			if request.Operations[0].Operation == resource.PatchOpReplace {
				return patchErr
			}
			if request.Operations[0].Operation == resource.PatchOpAdd {
				f := append(object.GetFinalizers(), request.Operations[0].Value.([]string)...)
				object.SetFinalizers(f)
			}
			return nil
		}
		o.AddFunc = func(c context.Context, object resource.Object) error {
			return nil
		}
		err := o.Add(context.TODO(), obj)
		require.NotNil(t, err)
		assert.Contains(t, err.Error(), patchErr.Error())
	})

	t.Run("success", func(t *testing.T) {
		obj := schema.ZeroValue()
		req := 0
		client.PatchIntoFunc = func(c context.Context, identifier resource.Identifier, request resource.PatchRequest, options resource.PatchOptions, object resource.Object) error {
			assert.Len(t, request.Operations, 2) // The finalizer operation, and the RV check
			if req == 0 {
				assert.Equal(t, resource.PatchOpAdd, request.Operations[0].Operation)
				assert.Equal(t, []string{o.addPendingFinalizer}, request.Operations[0].Value)
				f := append(object.GetFinalizers(), request.Operations[0].Value.([]string)...)
				object.SetFinalizers(f)
			} else {
				assert.Equal(t, resource.PatchOpReplace, request.Operations[0].Operation)
				assert.Equal(t, o.finalizer, request.Operations[0].Value)
			}
			req++
			return nil
		}
		o.AddFunc = func(c context.Context, object resource.Object) error {
			return nil
		}
		err := o.Add(context.TODO(), obj)
		assert.Nil(t, err)
	})
}

func TestOpinionatedWatcher_Update(t *testing.T) {
	ex := &resource.TypedSpecObject[string]{}
	schema := resource.NewSimpleSchema("group", "version", ex, &resource.TypedList[*resource.TypedSpecObject[string]]{})
	client := &mockPatchClient{}
	o, err := NewOpinionatedWatcher(schema, client, OpinionatedWatcherConfig{})
	assert.Nil(t, err)

	t.Run("nil old", func(t *testing.T) {
		err := o.Update(context.TODO(), nil, schema.ZeroValue())
		assert.Equal(t, fmt.Errorf("old cannot be nil"), err)
	})

	t.Run("nil new", func(t *testing.T) {
		err := o.Update(context.TODO(), schema.ZeroValue(), nil)
		assert.Equal(t, fmt.Errorf("new cannot be nil"), err)
	})

	t.Run("same generation", func(t *testing.T) {
		o.UpdateFunc = func(ctx context.Context, old resource.Object, new resource.Object) error {
			assert.Fail(t, "update should not be called")
			return nil
		}
		o.DeleteFunc = func(ctx context.Context, object resource.Object) error {
			assert.Fail(t, "delete should not be called")
			return nil
		}
		old := schema.ZeroValue()
		new := schema.ZeroValue()
		old.SetGeneration(1)
		new.SetGeneration(1)
		err := o.Update(context.TODO(), old, new)
		assert.Nil(t, err)
	})

	t.Run("delete, not waiting on us", func(t *testing.T) {
		o.UpdateFunc = func(ctx context.Context, old resource.Object, new resource.Object) error {
			assert.Fail(t, "update should not be called")
			return nil
		}
		o.DeleteFunc = func(ctx context.Context, object resource.Object) error {
			assert.Fail(t, "delete should not be called")
			return nil
		}
		new := schema.ZeroValue()
		dt := metav1.NewTime(time.Time{})
		new.SetDeletionTimestamp(&dt)
		new.SetFinalizers([]string{o.finalizer + "_not"})
		err := o.Update(context.TODO(), schema.ZeroValue(), new)
		assert.Nil(t, err)
	})

	t.Run("delete, delete error", func(t *testing.T) {
		obj := schema.ZeroValue()
		dt := metav1.NewTime(time.Time{})
		obj.SetDeletionTimestamp(&dt)
		obj.SetFinalizers([]string{o.finalizer})
		o.UpdateFunc = func(ctx context.Context, old resource.Object, new resource.Object) error {
			assert.Fail(t, "update should not be called")
			return nil
		}
		deleteErr := fmt.Errorf("I AM ERROR")
		o.DeleteFunc = func(c context.Context, object resource.Object) error {
			assert.Equal(t, obj, object)
			return deleteErr
		}
		client.PatchIntoFunc = func(ctx context.Context, identifier resource.Identifier, request resource.PatchRequest, options resource.PatchOptions, object resource.Object) error {
			assert.Fail(t, "patch should not be called for a failed delete")
			return nil
		}
		err := o.Update(context.TODO(), schema.ZeroValue(), obj)
		assert.Equal(t, deleteErr, err)
	})

	t.Run("delete with unchanged generation, patch error", func(t *testing.T) {
		old := schema.ZeroValue()
		old.SetGeneration(1)
		obj := old.Copy()
		dt := metav1.NewTime(time.Time{})
		obj.SetDeletionTimestamp(&dt)
		obj.SetFinalizers([]string{o.finalizer})
		o.UpdateFunc = func(ctx context.Context, old resource.Object, new resource.Object) error {
			assert.Fail(t, "update should not be called")
			return nil
		}
		deleted := false
		o.DeleteFunc = func(c context.Context, object resource.Object) error {
			deleted = true
			assert.Equal(t, obj, object)
			return nil
		}
		patchErr := fmt.Errorf("ICH BIN ERROR")
		client.PatchIntoFunc = func(ctx context.Context, identifier resource.Identifier, request resource.PatchRequest, options resource.PatchOptions, object resource.Object) error {
			assert.Equal(t, resource.PatchOpReplace, request.Operations[0].Operation)
			return patchErr
		}
		require.NoError(t, o.Update(t.Context(), old, obj))
		assert.False(t, deleted, "stock watch skips same-generation updates")
		err := o.Update(ContextWithDelivery(t.Context(), DeliveryLive), old, obj)
		assert.True(t, deleted)
		expectedErr := NewFinalizerOperationError(patchErr, resource.PatchRequest{Operations: []resource.PatchOperation{{Path: "/metadata/finalizers", Operation: resource.PatchOpReplace, Value: []string{}}, {Path: "/metadata/resourceVersion", Operation: resource.PatchOpReplace, Value: obj.GetResourceVersion()}}})
		assert.Equal(t, expectedErr, err)
	})

	t.Run("repeated deletion waits for LIST recovery", func(t *testing.T) {
		obj := schema.ZeroValue()
		obj.SetGeneration(1)
		dt := metav1.Now()
		obj.SetDeletionTimestamp(&dt)
		obj.SetFinalizers([]string{o.finalizer})
		deletes := 0
		o.DeleteFunc = func(context.Context, resource.Object) error {
			deletes++
			return nil
		}
		client.PatchIntoFunc = func(context.Context, resource.Identifier, resource.PatchRequest, resource.PatchOptions, resource.Object) error {
			return nil
		}
		require.NoError(t, o.Update(ContextWithDelivery(t.Context(), DeliveryLive), obj.Copy(), obj.Copy()))
		require.Zero(t, deletes)
		require.NoError(t, o.Update(ContextWithDelivery(t.Context(), DeliveryRelist), obj.Copy(), obj.Copy()))
		require.Equal(t, 1, deletes)
	})

	t.Run("delete, patch RV mismatch", func(t *testing.T) {
		obj := schema.ZeroValue()
		dt := metav1.NewTime(time.Time{})
		obj.SetDeletionTimestamp(&dt)
		obj.SetFinalizers([]string{o.finalizer})
		attempts := 0
		client.PatchIntoFunc = func(ctx context.Context, identifier resource.Identifier, request resource.PatchRequest, options resource.PatchOptions, object resource.Object) error {
			attempts++
			if attempts <= 2 {
				return &apierrors.StatusError{
					ErrStatus: metav1.Status{
						Code: http.StatusConflict,
					},
				}
			}
			return nil
		}
		client.GetIntoFunc = func(ctx context.Context, i resource.Identifier, o resource.Object) error {
			o.SetResourceVersion(strconv.Itoa(attempts))
			return nil
		}
		deleteCalled := false
		o.DeleteFunc = func(c context.Context, object resource.Object) error {
			deleteCalled = true
			return nil
		}
		err := o.Update(context.TODO(), schema.ZeroValue(), obj)
		assert.NoError(t, err)
		assert.Equal(t, 3, attempts)
		assert.Equal(t, "2", obj.GetResourceVersion()) // After the second attempt, we don't call GetInto anymore because the patch isn't rejected
		assert.True(t, deleteCalled)
	})

	for _, tc := range []struct {
		name       string
		before     int64
		after      int64
		wantUpdate bool
	}{
		{name: "finalizer added with unchanged generation", before: 1, after: 1},
		{name: "finalizer added along with a spec update", before: 1, after: 2, wantUpdate: true},
		{name: "finalizer added with unknown generations", wantUpdate: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			old := schema.ZeroValue()
			old.SetGeneration(tc.before)
			require.NoError(t, old.SetSpec("old spec"))
			updated := old.Copy()
			updated.SetGeneration(tc.after)
			updated.SetFinalizers([]string{o.finalizer})
			if tc.wantUpdate {
				require.NoError(t, updated.SetSpec("new spec"))
			}
			called := false
			o.UpdateFunc = func(_ context.Context, before, after resource.Object) error {
				called = true
				assert.Equal(t, "old spec", before.GetSpec())
				assert.Equal(t, "new spec", after.GetSpec())
				return nil
			}
			require.NoError(t, o.Update(t.Context(), old, updated))
			require.False(t, called, "stock watch skips updates that add the finalizer")
			require.NoError(t, o.Update(ContextWithDelivery(t.Context(), DeliveryLive), old, updated))
			require.Equal(t, tc.wantUpdate, called)
		})
	}

	t.Run("recovery LIST retries failed initialization", func(t *testing.T) {
		item := schema.ZeroValue()
		item.SetGeneration(1)
		item.SetUID("original")
		old := item.Copy()
		client.PatchIntoFunc = func(_ context.Context, _ resource.Identifier, req resource.PatchRequest, _ resource.PatchOptions, obj resource.Object) error {
			switch req.Operations[0].Operation {
			case resource.PatchOpAdd:
				obj.SetFinalizers([]string{o.addPendingFinalizer})
			case resource.PatchOpReplace:
				assert.Equal(t, o.finalizer, req.Operations[0].Value)
				obj.SetFinalizers([]string{o.finalizer})
			}
			return nil
		}
		client.GetIntoFunc = func(_ context.Context, _ resource.Identifier, into resource.Object) error {
			into.SetUID(item.GetUID())
			into.SetGeneration(item.GetGeneration())
			into.SetFinalizers(slices.Clone(item.GetFinalizers()))
			return nil
		}
		attempts := 0
		o.AddFunc = func(context.Context, resource.Object) error {
			attempts++
			if attempts == 1 {
				return fmt.Errorf("initialization failed")
			}
			return nil
		}
		o.UpdateFunc = func(context.Context, resource.Object, resource.Object) error {
			t.Error("initialization should use Add")
			return nil
		}

		require.ErrorContains(t, o.Add(t.Context(), item), "initialization failed")
		require.Equal(t, []string{o.addPendingFinalizer}, item.GetFinalizers())
		require.NoError(t, o.Update(t.Context(), old, item))
		require.Equal(t, 1, attempts, "a live same-generation update should not retry Add")
		require.NoError(t, o.Update(ContextWithDelivery(t.Context(), DeliveryRelist), old, item))
		require.Equal(t, 2, attempts)
		require.Equal(t, []string{o.addPendingFinalizer}, item.GetFinalizers(), "the LIST object stays unchanged")
	})

	t.Run("update", func(t *testing.T) {
		obj := schema.ZeroValue()
		obj.SetFinalizers([]string{o.finalizer})
		obj2 := schema.ZeroValue()
		obj2.SetFinalizers([]string{o.finalizer})

		updateErr := fmt.Errorf("SOY ERROR")
		o.UpdateFunc = func(c context.Context, old resource.Object, new resource.Object) error {
			assert.Equal(t, obj, old)
			assert.Equal(t, obj2, new)
			return updateErr
		}
		o.DeleteFunc = func(ctx context.Context, object resource.Object) error {
			assert.Fail(t, "delete should not be called")
			return nil
		}
		client.PatchIntoFunc = func(ctx context.Context, identifier resource.Identifier, request resource.PatchRequest, options resource.PatchOptions, object resource.Object) error {
			assert.Fail(t, "patch should not be called")
			return nil
		}

		err := o.Update(context.TODO(), obj, obj2)
		assert.Equal(t, updateErr, err)
	})
}

func TestOpinionatedWatcher_Delete(t *testing.T) {
	ex := &resource.TypedSpecObject[string]{}
	schema := resource.NewSimpleSchema("group", "version", ex, &resource.TypedList[*resource.TypedSpecObject[string]]{})
	client := &mockPatchClient{}
	o, err := NewOpinionatedWatcher(schema, client, OpinionatedWatcherConfig{})
	assert.Nil(t, err)

	// Delete should do nothing
	client.PatchIntoFunc = func(ctx context.Context, identifier resource.Identifier, request resource.PatchRequest, options resource.PatchOptions, object resource.Object) error {
		assert.Fail(t, "patch should not be called")
		return nil
	}
	o.DeleteFunc = func(ctx context.Context, object resource.Object) error {
		assert.Fail(t, "delete should not be called")
		return nil
	}
	assert.Nil(t, o.Delete(context.TODO(), schema.ZeroValue()))
}

type mockPatchClient struct {
	PatchIntoFunc func(context.Context, resource.Identifier, resource.PatchRequest, resource.PatchOptions, resource.Object) error
	GetIntoFunc   func(context.Context, resource.Identifier, resource.Object) error
}

func (p *mockPatchClient) PatchInto(ctx context.Context, identifier resource.Identifier, patch resource.PatchRequest, options resource.PatchOptions, into resource.Object) error {
	if p.PatchIntoFunc != nil {
		return p.PatchIntoFunc(ctx, identifier, patch, options, into)
	}
	return nil
}

func (p *mockPatchClient) GetInto(ctx context.Context, identifier resource.Identifier, into resource.Object) error {
	if p.GetIntoFunc != nil {
		return p.GetIntoFunc(ctx, identifier, into)
	}
	return nil
}

func TestOpinionatedWatcherRefreshesUnfinishedRelistObjects(t *testing.T) {
	kind := resource.NewSimpleSchema("group", "version", &resource.TypedSpecObject[string]{}, &resource.TypedList[*resource.TypedSpecObject[string]]{})
	for _, tc := range []struct {
		name              string
		uid               string
		listedGeneration  int64
		currentGeneration int64
		completed         bool
		want              []string
	}{
		{name: "already completed", uid: "original", listedGeneration: 1, currentGeneration: 1, completed: true},
		{name: "already completed with a spec change", uid: "original", listedGeneration: 2, currentGeneration: 2, completed: true, want: []string{"update"}},
		{name: "spec changed after listing", uid: "original", listedGeneration: 1, currentGeneration: 2, completed: true, want: []string{"update"}},
		{name: "replacement", uid: "replacement", listedGeneration: 2, currentGeneration: 2},
		{name: "unfinished with a spec change", uid: "original", listedGeneration: 2, currentGeneration: 2, want: []string{"protect", "add", "complete"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			old := kind.ZeroValue()
			old.SetName("item")
			old.SetNamespace("default")
			old.SetUID("original")
			old.SetResourceVersion("10")
			old.SetGeneration(1)
			listed := old.Copy()
			listed.SetResourceVersion("11")
			listed.SetGeneration(tc.listedGeneration)
			require.NoError(t, listed.SetSpec("listed"))

			var calls []string
			client := &mockPatchClient{}
			watcher, err := NewOpinionatedWatcher(kind, client, OpinionatedWatcherConfig{})
			require.NoError(t, err)
			client.GetIntoFunc = func(_ context.Context, id resource.Identifier, into resource.Object) error {
				assert.Equal(t, listed.GetStaticMetadata().Identifier(), id)
				into.SetName(id.Name)
				into.SetNamespace(id.Namespace)
				into.SetUID(types.UID(tc.uid))
				into.SetGeneration(tc.currentGeneration)
				into.SetResourceVersion("12")
				if tc.completed {
					into.SetFinalizers([]string{watcher.finalizer})
				}
				return into.SetSpec("current")
			}
			client.PatchIntoFunc = func(_ context.Context, _ resource.Identifier, req resource.PatchRequest, _ resource.PatchOptions, into resource.Object) error {
				switch req.Operations[0].Operation {
				case resource.PatchOpAdd:
					calls = append(calls, "protect")
					into.SetFinalizers([]string{watcher.addPendingFinalizer})
				case resource.PatchOpReplace:
					calls = append(calls, "complete")
				}
				return nil
			}
			watcher.AddFunc = func(_ context.Context, obj resource.Object) error {
				calls = append(calls, "add")
				assert.Equal(t, "current", obj.GetSpec())
				assert.Contains(t, obj.GetFinalizers(), watcher.addPendingFinalizer)
				return nil
			}
			watcher.UpdateFunc = func(_ context.Context, _, obj resource.Object) error {
				calls = append(calls, "update")
				assert.Equal(t, "current", obj.GetSpec())
				return nil
			}

			require.NoError(t, watcher.Update(ContextWithDelivery(t.Context(), DeliveryRelist), old, listed))
			assert.Equal(t, tc.want, calls)
			assert.Empty(t, listed.GetFinalizers())
		})
	}
}
