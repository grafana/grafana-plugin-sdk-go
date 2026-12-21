package resourceclient

import (
	"context"
	"errors"
	"github.com/grafana/grafana-plugin-sdk-go/v3/resource"
	"testing"

	"github.com/stretchr/testify/assert"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

func TestUpdateObject(t *testing.T) {
	ctx := context.Background()
	getObject := func(name string) *resource.UntypedObject {
		return &resource.UntypedObject{
			Kind:            "UntypedObject",
			APIVersion:      "test.grafana.app",
			Name:            name,
			Namespace:       "namespace",
			ResourceVersion: "1",
			Labels: map[string]string{
				"foo": "bar",
			},
			Spec: map[string]any{
				"foo": "bar",
			},
		}
	}
	t.Run("nil client", func(t *testing.T) {
		resp, err := UpdateObject[runtime.Object](ctx, nil, resource.Identifier{}, nil, resource.UpdateOptions{})
		assert.Nil(t, resp)
		assert.EqualError(t, err, "client must not be nil")
	})
	t.Run("nil updateFunc", func(t *testing.T) {
		resp, err := UpdateObject[runtime.Object](ctx, &mockClient{}, resource.Identifier{}, nil, resource.UpdateOptions{})
		assert.Nil(t, resp)
		assert.EqualError(t, err, "updateFunc must not be nil")
	})
	t.Run("get error", func(t *testing.T) {
		getErr := errors.New("I AM ERROR")
		resp, err := UpdateObject[runtime.Object](ctx, &mockClient{
			GetFunc: func(context.Context, resource.Identifier) (runtime.Object, error) {
				return nil, getErr
			},
		}, resource.Identifier{}, func(obj runtime.Object, isRetry bool) (runtime.Object, error) {
			t.Fatalf("should not call updateFunc")
			return nil, nil
		}, resource.UpdateOptions{})
		assert.Nil(t, resp)
		assert.EqualError(t, err, getErr.Error())
	})
	t.Run("updateFunc error", func(t *testing.T) {
		funcErr := errors.New("I AM ERROR")
		getObj := getObject("foo")
		resp, err := UpdateObject[runtime.Object](ctx, &mockClient{
			GetFunc: func(context.Context, resource.Identifier) (runtime.Object, error) {
				return getObj, nil
			},
			UpdateFunc: func(ctx context.Context, identifier resource.Identifier, obj runtime.Object, options resource.UpdateOptions) (runtime.Object, error) {
				t.Fatalf("should not call Update")
				return nil, nil
			},
		}, resource.Identifier{}, func(obj runtime.Object, isRetry bool) (runtime.Object, error) {
			assert.Equal(t, getObj, obj)
			return nil, funcErr
		}, resource.UpdateOptions{})
		assert.Nil(t, resp)
		assert.EqualError(t, err, funcErr.Error())
	})
	t.Run("missing RV after update", func(t *testing.T) {
		getObj := getObject("foo")
		resp, err := UpdateObject(ctx, &mockClient{
			GetFunc: func(context.Context, resource.Identifier) (runtime.Object, error) {
				return getObj, nil
			},
			UpdateFunc: func(ctx context.Context, identifier resource.Identifier, obj runtime.Object, options resource.UpdateOptions) (runtime.Object, error) {
				t.Fatalf("should not call Update")
				return nil, nil
			},
		}, resource.Identifier{}, func(obj *resource.UntypedObject, isRetry bool) (*resource.UntypedObject, error) {
			assert.Equal(t, getObj, obj)
			obj.SetResourceVersion("")
			return obj, nil
		}, resource.UpdateOptions{})
		assert.Nil(t, resp)
		assert.Equal(t, ErrMissingResourceVersion, err)
	})
	t.Run("update non-409 error", func(t *testing.T) {
		updateErr := errors.New("I AM ERROR")
		getObj := getObject("foo")
		updateCalls := 0
		updateFuncCalls := 0
		resp, err := UpdateObject(ctx, &mockClient{
			GetFunc: func(context.Context, resource.Identifier) (runtime.Object, error) {
				return getObj, nil
			},
			UpdateFunc: func(ctx context.Context, identifier resource.Identifier, obj runtime.Object, options resource.UpdateOptions) (runtime.Object, error) {
				updateCalls++
				assert.Equal(t, getObj, obj)
				assert.Equal(t, "bar2", obj.(*resource.UntypedObject).GetLabels()["foo"])
				return nil, updateErr
			},
		}, resource.Identifier{}, func(obj *resource.UntypedObject, isRetry bool) (*resource.UntypedObject, error) {
			updateFuncCalls++
			assert.Equal(t, getObj, obj)
			obj.SetLabels(map[string]string{
				"foo": "bar2",
			})
			return obj, nil
		}, resource.UpdateOptions{})
		assert.Nil(t, resp)
		assert.EqualError(t, err, updateErr.Error())
		assert.Equal(t, 1, updateFuncCalls)
		assert.Equal(t, 1, updateCalls)
	})
	t.Run("update 409 (each retry)", func(t *testing.T) {
		updateErr := apierrors.NewConflict(schema.GroupResource{}, "name", errors.New("I AM ERROR"))
		getObj := getObject("foo")
		updateCalls := 0
		updateFuncCalls := 0
		resp, err := UpdateObject(ctx, &mockClient{
			GetFunc: func(context.Context, resource.Identifier) (runtime.Object, error) {
				return getObj, nil
			},
			UpdateFunc: func(ctx context.Context, identifier resource.Identifier, obj runtime.Object, options resource.UpdateOptions) (runtime.Object, error) {
				updateCalls++
				assert.Equal(t, getObj, obj)
				assert.Equal(t, "bar2", obj.(*resource.UntypedObject).GetLabels()["foo"])
				return nil, updateErr
			},
		}, resource.Identifier{}, func(obj *resource.UntypedObject, isRetry bool) (*resource.UntypedObject, error) {
			assert.Equal(t, updateFuncCalls > 0, isRetry)
			updateFuncCalls++
			assert.Equal(t, getObj, obj)
			obj.SetLabels(map[string]string{
				"foo": "bar2",
			})
			return obj, nil
		}, resource.UpdateOptions{})
		assert.Nil(t, resp)
		assert.Equal(t, updateErr, err)
		assert.Equal(t, 3, updateFuncCalls)
		assert.Equal(t, 3, updateCalls)
	})
	t.Run("update 409, success on retry", func(t *testing.T) {
		updateErr := apierrors.NewConflict(schema.GroupResource{}, "name", errors.New("I AM ERROR"))
		getObj := getObject("foo")
		retryObj := getObject("foo2")
		updatedObj := getObject("bar")
		funcObj := getObject("foobar")
		funcObj.SetLabels(map[string]string{"foo": "bar"})
		updateCalls := 0
		updateFuncCalls := 0
		getCalls := 0
		resp, err := UpdateObject(ctx, &mockClient{
			GetFunc: func(context.Context, resource.Identifier) (runtime.Object, error) {
				getCalls++
				if getCalls > 1 {
					return retryObj, nil
				}
				return getObj, nil
			},
			UpdateFunc: func(ctx context.Context, identifier resource.Identifier, obj runtime.Object, options resource.UpdateOptions) (runtime.Object, error) {
				updateCalls++
				assert.Equal(t, funcObj, obj)
				if updateCalls == 2 {
					return updatedObj, nil
				}
				return nil, updateErr
			},
		}, resource.Identifier{}, func(obj *resource.UntypedObject, isRetry bool) (*resource.UntypedObject, error) {
			assert.Equal(t, updateFuncCalls > 0, isRetry)
			if updateFuncCalls == 0 {
				assert.Equal(t, getObj, obj)
			} else {
				assert.Equal(t, retryObj, obj)
			}
			updateFuncCalls++
			return funcObj, nil
		}, resource.UpdateOptions{})
		assert.Same(t, updatedObj, resp)
		assert.NoError(t, err)
		assert.Equal(t, 2, updateFuncCalls)
		assert.Equal(t, 2, updateCalls)
	})
	t.Run("success", func(t *testing.T) {
		updated := getObject("bar")
		opts := resource.UpdateOptions{Subresource: "status", DryRun: true, ResourceVersion: "old"}
		resp, err := UpdateObject(ctx, &mockClient{
			GetFunc: func(context.Context, resource.Identifier) (runtime.Object, error) {
				return getObject("foo"), nil
			},
			UpdateFunc: func(_ context.Context, _ resource.Identifier, _ runtime.Object, got resource.UpdateOptions) (runtime.Object, error) {
				assert.Equal(t, resource.UpdateOptions{Subresource: "status", DryRun: true, ResourceVersion: "1"}, got)
				return updated, nil
			},
		}, resource.Identifier{}, func(obj *resource.UntypedObject, retry bool) (*resource.UntypedObject, error) {
			assert.False(t, retry)
			return obj, nil
		}, opts)
		assert.NoError(t, err)
		assert.Same(t, updated, resp)
	})
}

type mockClient struct {
	resource.Client
	GetFunc    func(context.Context, resource.Identifier) (runtime.Object, error)
	UpdateFunc func(context.Context, resource.Identifier, runtime.Object, resource.UpdateOptions) (runtime.Object, error)
	ListFunc   func(context.Context, string, resource.ListOptions) (resource.ListObject, error)
}

func (c *mockClient) Get(ctx context.Context, id resource.Identifier) (runtime.Object, error) {
	return c.GetFunc(ctx, id)
}

func (c *mockClient) Update(ctx context.Context, id resource.Identifier, obj runtime.Object, opts resource.UpdateOptions) (runtime.Object, error) {
	return c.UpdateFunc(ctx, id, obj, opts)
}

func (c *mockClient) List(ctx context.Context, ns string, opts resource.ListOptions) (resource.ListObject, error) {
	return c.ListFunc(ctx, ns, opts)
}
