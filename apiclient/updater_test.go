package apiclient

import (
	"bytes"
	"context"
	"errors"
	"github.com/grafana/grafana-plugin-sdk-go/v3/resource"
	"testing"

	"github.com/stretchr/testify/assert"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

func TestUpdateObject(t *testing.T) {
	ctx := context.Background()
	getObject := func(name string) *resource.UntypedObject {
		return &resource.UntypedObject{
			TypeMeta: metav1.TypeMeta{
				Kind:       "UntypedObject",
				APIVersion: "test.grafana.app",
			},
			ObjectMeta: metav1.ObjectMeta{
				Name:            name,
				Namespace:       "namespace",
				ResourceVersion: "1",
				Labels: map[string]string{
					"foo": "bar",
				},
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
			UpdateIntoFunc: func(ctx context.Context, identifier resource.Identifier, obj runtime.Object, options resource.UpdateOptions, into runtime.Object) error {
				t.Fatalf("should not call UpdateInto")
				return nil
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
			UpdateIntoFunc: func(ctx context.Context, identifier resource.Identifier, obj runtime.Object, options resource.UpdateOptions, into runtime.Object) error {
				t.Fatalf("should not call UpdateInto")
				return nil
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
		updateIntoCalls := 0
		updateFuncCalls := 0
		resp, err := UpdateObject(ctx, &mockClient{
			GetFunc: func(context.Context, resource.Identifier) (runtime.Object, error) {
				return getObj, nil
			},
			UpdateIntoFunc: func(ctx context.Context, identifier resource.Identifier, obj runtime.Object, options resource.UpdateOptions, into runtime.Object) error {
				updateIntoCalls++
				assert.Equal(t, getObj, obj)
				assert.Equal(t, "bar2", obj.(*resource.UntypedObject).GetLabels()["foo"])
				return updateErr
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
		assert.Equal(t, 1, updateIntoCalls)
	})
	t.Run("update 409 (each retry)", func(t *testing.T) {
		updateErr := apierrors.NewConflict(schema.GroupResource{}, "name", errors.New("I AM ERROR"))
		getObj := getObject("foo")
		updateIntoCalls := 0
		updateFuncCalls := 0
		resp, err := UpdateObject(ctx, &mockClient{
			GetFunc: func(context.Context, resource.Identifier) (runtime.Object, error) {
				return getObj, nil
			},
			GetIntoFunc: func(ctx context.Context, identifier resource.Identifier, into runtime.Object) error {
				return nil
			},
			UpdateIntoFunc: func(ctx context.Context, identifier resource.Identifier, obj runtime.Object, options resource.UpdateOptions, into runtime.Object) error {
				updateIntoCalls++
				assert.Equal(t, getObj, obj)
				assert.Equal(t, "bar2", obj.(*resource.UntypedObject).GetLabels()["foo"])
				return updateErr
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
		assert.Equal(t, 3, updateIntoCalls)
	})
	t.Run("update 409, success on retry", func(t *testing.T) {
		updateErr := apierrors.NewConflict(schema.GroupResource{}, "name", errors.New("I AM ERROR"))
		getObj := getObject("foo")
		getIntoObj := getObject("foo2")
		updatedObj := getObject("bar")
		funcObj := getObject("foobar")
		funcObj.SetLabels(map[string]string{"foo": "bar"})
		updateIntoCalls := 0
		updateFuncCalls := 0
		getCalls := 0
		getIntoCalls := 0
		resp, err := UpdateObject(ctx, &mockClient{
			GetFunc: func(context.Context, resource.Identifier) (runtime.Object, error) {
				getCalls++
				return getObj, nil
			},
			GetIntoFunc: func(ctx context.Context, identifier resource.Identifier, into runtime.Object) error {
				getIntoCalls++
				codec := resource.NewJSONCodec()
				buf := &bytes.Buffer{}
				codec.Write(buf, getIntoObj)
				return codec.Read(buf, into)
			},
			UpdateIntoFunc: func(ctx context.Context, identifier resource.Identifier, obj runtime.Object, options resource.UpdateOptions, into runtime.Object) error {
				updateIntoCalls++
				assert.Equal(t, funcObj, obj)
				if updateIntoCalls == 2 {
					codec := resource.NewJSONCodec()
					buf := &bytes.Buffer{}
					codec.Write(buf, updatedObj)
					return codec.Read(buf, into)
				}
				return updateErr
			},
		}, resource.Identifier{}, func(obj *resource.UntypedObject, isRetry bool) (*resource.UntypedObject, error) {
			assert.Equal(t, updateFuncCalls > 0, isRetry)
			if updateFuncCalls == 0 {
				assert.Equal(t, getObj, obj)
			} else {
				assert.Equal(t, getIntoObj, obj)
			}
			updateFuncCalls++
			return funcObj, nil
		}, resource.UpdateOptions{})
		assert.Equal(t, updatedObj, resp)
		assert.NoError(t, err)
		assert.Equal(t, 2, updateFuncCalls)
		assert.Equal(t, 2, updateIntoCalls)
	})
	t.Run("success", func(t *testing.T) {
		getObj := getObject("foo")
		getIntoObj := getObject("foo2")
		updatedObj := getObject("bar")
		updateIntoCalls := 0
		updateFuncCalls := 0
		getCalls := 0
		getIntoCalls := 0
		resp, err := UpdateObject(ctx, &mockClient{
			GetFunc: func(context.Context, resource.Identifier) (runtime.Object, error) {
				getCalls++
				return getObj, nil
			},
			GetIntoFunc: func(ctx context.Context, identifier resource.Identifier, into runtime.Object) error {
				getIntoCalls++
				codec := resource.NewJSONCodec()
				buf := &bytes.Buffer{}
				codec.Write(buf, getIntoObj)
				return codec.Read(buf, into)
			},
			UpdateIntoFunc: func(ctx context.Context, identifier resource.Identifier, obj runtime.Object, options resource.UpdateOptions, into runtime.Object) error {
				updateIntoCalls++
				codec := resource.NewJSONCodec()
				buf := &bytes.Buffer{}
				codec.Write(buf, updatedObj)
				return codec.Read(buf, into)
			},
		}, resource.Identifier{}, func(obj *resource.UntypedObject, isRetry bool) (*resource.UntypedObject, error) {
			assert.Equal(t, updateFuncCalls > 0, isRetry)
			if updateFuncCalls == 0 {
				assert.Equal(t, getObj, obj)
			} else {
				assert.Equal(t, getIntoObj, obj)
			}
			updateFuncCalls++
			obj.SetLabels(map[string]string{
				"foo": "bar2",
			})
			return obj, nil
		}, resource.UpdateOptions{})
		assert.Equal(t, updatedObj, resp)
		assert.NoError(t, err)
		assert.Equal(t, 1, updateFuncCalls)
		assert.Equal(t, 1, updateIntoCalls)
	})
}

type mockClient struct {
	GetFunc                func(ctx context.Context, identifier resource.Identifier) (runtime.Object, error)
	GetIntoFunc            func(ctx context.Context, identifier resource.Identifier, into runtime.Object) error
	CreateFunc             func(ctx context.Context, identifier resource.Identifier, obj runtime.Object, options resource.CreateOptions) (runtime.Object, error)
	CreateIntoFunc         func(ctx context.Context, identifier resource.Identifier, obj runtime.Object, options resource.CreateOptions, into runtime.Object) error
	UpdateFunc             func(ctx context.Context, identifier resource.Identifier, obj runtime.Object, options resource.UpdateOptions) (runtime.Object, error)
	UpdateIntoFunc         func(ctx context.Context, identifier resource.Identifier, obj runtime.Object, options resource.UpdateOptions, into runtime.Object) error
	PatchFunc              func(ctx context.Context, identifier resource.Identifier, patch resource.PatchRequest, options resource.PatchOptions) (runtime.Object, error)
	PatchIntoFunc          func(ctx context.Context, identifier resource.Identifier, patch resource.PatchRequest, options resource.PatchOptions, into runtime.Object) error
	DeleteFunc             func(ctx context.Context, identifier resource.Identifier, options resource.DeleteOptions) error
	ListFunc               func(ctx context.Context, namespace string, options resource.ListOptions) (resource.ListObject, error)
	ListIntoFunc           func(ctx context.Context, namespace string, options resource.ListOptions, into resource.ListObject) error
	SubresourceRequestFunc func(ctx context.Context, identifier resource.Identifier, options resource.CustomRouteRequestOptions) ([]byte, error)
}

func (c *mockClient) Get(ctx context.Context, identifier resource.Identifier) (runtime.Object, error) {
	if c.GetFunc != nil {
		return c.GetFunc(ctx, identifier)
	}
	return nil, nil
}

func (c *mockClient) GetInto(ctx context.Context, identifier resource.Identifier, into runtime.Object) error {
	if c.GetIntoFunc != nil {
		return c.GetIntoFunc(ctx, identifier, into)
	}
	return nil
}

func (c *mockClient) Create(ctx context.Context, identifier resource.Identifier, obj runtime.Object, options resource.CreateOptions) (runtime.Object, error) {
	if c.CreateFunc != nil {
		return c.CreateFunc(ctx, identifier, obj, options)
	}
	return nil, nil
}

func (c *mockClient) CreateInto(ctx context.Context, identifier resource.Identifier, obj runtime.Object, options resource.CreateOptions, into runtime.Object) error {
	if c.CreateIntoFunc != nil {
		return c.CreateIntoFunc(ctx, identifier, obj, options, into)
	}
	return nil
}

func (c *mockClient) Update(ctx context.Context, identifier resource.Identifier, obj runtime.Object, options resource.UpdateOptions) (runtime.Object, error) {
	if c.UpdateFunc != nil {
		return c.UpdateFunc(ctx, identifier, obj, options)
	}
	return nil, nil
}

func (c *mockClient) UpdateInto(ctx context.Context, identifier resource.Identifier, obj runtime.Object, options resource.UpdateOptions, into runtime.Object) error {
	if c.UpdateIntoFunc != nil {
		return c.UpdateIntoFunc(ctx, identifier, obj, options, into)
	}
	return nil
}

func (c *mockClient) Patch(ctx context.Context, identifier resource.Identifier, patch resource.PatchRequest, options resource.PatchOptions) (runtime.Object, error) {
	if c.PatchFunc != nil {
		return c.PatchFunc(ctx, identifier, patch, options)
	}
	return nil, nil
}

func (c *mockClient) PatchInto(ctx context.Context, identifier resource.Identifier, patch resource.PatchRequest, options resource.PatchOptions, into runtime.Object) error {
	if c.PatchIntoFunc != nil {
		return c.PatchIntoFunc(ctx, identifier, patch, options, into)
	}
	return nil
}

func (c *mockClient) Delete(ctx context.Context, identifier resource.Identifier, options resource.DeleteOptions) error {
	if c.DeleteFunc != nil {
		return c.DeleteFunc(ctx, identifier, options)
	}
	return nil
}

func (c *mockClient) List(ctx context.Context, namespace string, options resource.ListOptions) (resource.ListObject, error) {
	if c.ListFunc != nil {
		return c.ListFunc(ctx, namespace, options)
	}
	return nil, nil
}

func (c *mockClient) ListInto(ctx context.Context, namespace string, options resource.ListOptions, into resource.ListObject) error {
	if c.ListIntoFunc != nil {
		return c.ListIntoFunc(ctx, namespace, options, into)
	}
	return nil
}

func (c *mockClient) SubresourceRequest(ctx context.Context, identifier resource.Identifier, options resource.CustomRouteRequestOptions) ([]byte, error) {
	if c.SubresourceRequestFunc != nil {
		return c.SubresourceRequestFunc(ctx, identifier, options)
	}
	return nil, nil
}
