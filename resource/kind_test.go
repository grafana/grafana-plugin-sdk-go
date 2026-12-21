package resource

import (
	"bytes"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

func TestKindIdentity(t *testing.T) {
	k := Kind{Group: "group", Version: "v1", Kind: "Widget", Resource: "widget-items", NewObject: func() runtime.Object { return &UntypedObject{} }}
	require.Equal(t, schema.GroupVersion{Group: "group", Version: "v1"}, k.GroupVersion())
	require.Equal(t, schema.GroupVersionKind{Group: "group", Version: "v1", Kind: "Widget"}, k.GroupVersionKind())
	require.Equal(t, schema.GroupVersionResource{Group: "group", Version: "v1", Resource: "widget-items"}, k.GroupVersionResource())
	require.Equal(t, schema.GroupResource{Group: "group", Resource: "widget-items"}, k.GroupResource())
	require.Empty(t, Kind{Kind: "Widget"}.GroupVersionResource().Resource)
	obj, err := k.NewIdentityObject(Identifier{Namespace: "ns", Name: "a"}, "42")
	require.NoError(t, err)
	require.Equal(t, k.GroupVersionKind(), obj.GetObjectKind().GroupVersionKind())
	item := obj.(*UntypedObject)
	require.Equal(t, "ns", item.Namespace)
	require.Equal(t, "a", item.Name)
	require.Equal(t, "42", item.ResourceVersion)
	_, err = Kind{}.NewIdentityObject(Identifier{}, "")
	require.Error(t, err)
}

func TestReadJSON(t *testing.T) {
	emptyJSONErr := json.NewDecoder(&bytes.Buffer{}).Decode(&struct{}{})
	unexpectedEndErr := json.Unmarshal([]byte{}, &struct{}{})

	tests := []struct {
		name  string
		input []byte
		obj   *UntypedObject
		err   error
	}{{
		name:  "nil bytes",
		input: nil,
		obj:   nil,
		err:   emptyJSONErr,
	}, {
		name:  "empty bytes",
		input: []byte{},
		obj:   nil,
		err:   emptyJSONErr,
	}, {
		name:  "missing Kind",
		input: []byte(`{"apiVersion":"foo.bar/v1","metadata":{}}`),
		err:   fmt.Errorf("error reading kind: %w", unexpectedEndErr),
	}, {
		name:  "missing APIVersion",
		input: []byte(`{"kind":"Foo","metadata":{}}`),
		err:   fmt.Errorf("error reading apiVersion: %w", unexpectedEndErr),
	}, {
		name:  "missing Metadata",
		input: []byte(`{"kind":"Foo","apiVersion":"foo.bar/v1"}`),
		err:   fmt.Errorf("error reading metadata: %w", unexpectedEndErr),
	}, {
		name:  "mostly empty",
		input: []byte(`{"kind":"Foo","apiVersion":"foo.bar/v1","metadata":{"namespace":"ns","name":"bar"}}`),
		obj: &UntypedObject{
			Kind:       "Foo",
			APIVersion: "foo.bar/v1",
			Namespace:  "ns",
			Name:       "bar",
		},
	}, {
		name:  "simple",
		input: []byte(`{"kind":"Foo","apiVersion":"foo.bar/v1","metadata":{"namespace":"ns","name":"bar"},"spec":{"foo":{"inner":"bar"}},"status":{"bar":"foo"}}`),
		obj: &UntypedObject{
			Kind:         "Foo",
			APIVersion:   "foo.bar/v1",
			Namespace:    "ns",
			Name:         "bar",
			Spec:         map[string]any{"foo": map[string]any{"inner": "bar"}},
			Subresources: map[string]json.RawMessage{"status": []byte(`{"bar":"foo"}`)},
		},
	}}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			out := &UntypedObject{}
			err := ReadJSON(bytes.NewReader(test.input), out)
			require.Equal(t, test.err, err)
			if test.obj != nil {
				assert.Equal(t, *test.obj, *out)
			}
		})
	}
}
