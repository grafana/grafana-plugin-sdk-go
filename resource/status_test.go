package resource_test

import (
	jsonv1 "encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	pluginproto "github.com/grafana/grafana-plugin-sdk-go/v3/genproto/v3/plugin"
	"github.com/grafana/grafana-plugin-sdk-go/v3/resource"
)

func TestAccessorStatusContainers(t *testing.T) {
	for name, obj := range map[string]any{
		"typed":        &resource.TypedSpecStatusObject[any, string]{},
		"unstructured": &unstructured.Unstructured{},
	} {
		t.Run(name, func(t *testing.T) {
			accessor, err := resource.Accessor(obj)
			require.NoError(t, err)
			require.NoError(t, accessor.SetStatus("ready"))
			status, err := accessor.GetStatus()
			require.NoError(t, err)
			require.Equal(t, "ready", status)
		})
	}
	t.Run("wrong type", func(t *testing.T) {
		obj := &resource.TypedSpecStatusObject[any, string]{}
		accessor, err := resource.Accessor(obj)
		require.NoError(t, err)
		require.Error(t, accessor.SetStatus(42))
		require.Error(t, accessor.SetStatus(nil))
		require.Empty(t, obj.Status)
	})
	t.Run("missing status", func(t *testing.T) {
		accessor, err := resource.Accessor(&resource.TypedSpecObject[any]{})
		require.NoError(t, err)
		_, err = accessor.GetStatus()
		require.Error(t, err)
		require.Error(t, accessor.SetStatus("ready"))
	})
	t.Run("untyped", func(t *testing.T) {
		obj := &resource.UntypedObject{}
		accessor, err := resource.Accessor(obj)
		require.NoError(t, err)
		for _, input := range []any{map[string]string{"state": "ready"}, []byte(`{"state":"ready"}`), jsonv1.RawMessage(`{"state":"ready"}`)} {
			require.NoError(t, accessor.SetStatus(input))
			status, err := accessor.GetStatus()
			require.NoError(t, err)
			require.JSONEq(t, `{"state":"ready"}`, string(status.(jsonv1.RawMessage)))
		}
	})
}

func TestStatusResultRoundTrip(t *testing.T) {
	want := metav1.Status{
		Status: metav1.StatusFailure, Code: http.StatusUnprocessableEntity,
		Message: "widget is invalid", Reason: metav1.StatusReasonInvalid,
		Details: &metav1.StatusDetails{
			Name: "one", Kind: "Widget", Group: "example.app", UID: "123", RetryAfterSeconds: 5,
			Causes: []metav1.StatusCause{
				{Type: metav1.CauseTypeFieldValueRequired, Field: "spec.title", Message: "required"},
				{Type: metav1.CauseTypeFieldValueInvalid, Field: "spec.size", Message: "must be positive"},
			},
		},
	}
	result := resource.StatusResult(fmt.Errorf("review: %w", &apierrors.StatusError{ErrStatus: want}))
	var got *apierrors.StatusError
	require.ErrorAs(t, resource.StatusError(result), &got)
	require.Equal(t, want, got.Status())
	require.NoError(t, resource.StatusError(nil))
	require.Nil(t, resource.StatusResult(nil))
	require.True(t, apierrors.IsInternalError(resource.StatusError(resource.StatusResult(fmt.Errorf("unknown")))))
	require.ErrorAs(t, resource.StatusError(&pluginproto.StatusResult{}), &got)
	require.EqualValues(t, http.StatusInternalServerError, got.Status().Code)
	require.Equal(t, metav1.StatusFailure, got.Status().Status)
}
