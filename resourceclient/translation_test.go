package resourceclient

import (
	"bytes"
	"encoding/json"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/grafana/grafana-plugin-sdk-go/v3/resource"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
)

var _ runtime.Object = &TestResourceObject{}

var createdTime = time.Now().Truncate(time.Second)
var updatedTime = time.Now()

func TestRawToListWithParser(t *testing.T) {
	ric := int64(2)
	completeList := k8sListWithItems{
		TypeMeta: metav1.TypeMeta{},
		Metadata: metav1.ListMeta{
			ResourceVersion:    "12345",
			Continue:           "abc",
			RemainingItemCount: &ric,
		},
		Items: []json.RawMessage{[]byte(`["a"]`), []byte(`["b"]`), []byte(`["c"]`)},
	}
	completeListJSON, _ := json.Marshal(completeList)

	tests := []struct {
		name          string
		raw           []byte
		into          resource.ListObject
		parser        func([]byte) (runtime.Object, error)
		expectedList  resource.ListObject
		expectedError error
	}{
		// TODO: add nil param test cases if this method becomes exported (possibility in the future)
		{
			name: "parser error",
			raw:  completeListJSON,
			into: &resource.UntypedList{},
			parser: func(bytes []byte) (runtime.Object, error) {
				return nil, fmt.Errorf("I AM ERROR")
			},
			expectedList:  &resource.UntypedList{},
			expectedError: fmt.Errorf("I AM ERROR"),
		},
		{
			name: "success",
			raw:  completeListJSON,
			into: &resource.UntypedList{},
			parser: func(bytes []byte) (runtime.Object, error) {
				// We're not testing the unmarshal of the objects, so let's just put the raw bytes of the list item
				// into the spec of a simpleobject. We can check against a SimpleObject with a spec of the bytes
				// in our expectedList.Items
				return &resource.TypedSpecObject[[]byte]{
					Spec: bytes,
				}, nil
			},
			expectedList: &resource.UntypedList{
				ResourceVersion:    completeList.Metadata.ResourceVersion,
				Continue:           completeList.Metadata.Continue,
				RemainingItemCount: completeList.Metadata.RemainingItemCount,
				Items: []runtime.Object{
					&resource.TypedSpecObject[[]byte]{
						Spec: []byte(`["a"]`),
					}, &resource.TypedSpecObject[[]byte]{
						Spec: []byte(`["b"]`),
					}, &resource.TypedSpecObject[[]byte]{
						Spec: []byte(`["c"]`),
					},
				},
			},
			expectedError: nil,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := rawToListWithParser(test.raw, test.into, test.parser)
			assert.Equal(t, test.expectedError, err)
			assert.Equal(t, test.expectedList.GetSelfLink(), test.into.GetSelfLink())
			assert.Equal(t, test.expectedList.GetContinue(), test.into.GetContinue())
			assert.Equal(t, test.expectedList.GetRemainingItemCount(), test.into.GetRemainingItemCount())
			assert.Equal(t, test.expectedList.GetResourceVersion(), test.into.GetResourceVersion())
			assert.Equal(t, test.expectedList.GetObjectKind().GroupVersionKind(), test.into.GetObjectKind().GroupVersionKind())
			// Compare list items as JSON, as the lists are slices of pointers and will be unequal
			expectedJSON, _ := json.Marshal(test.expectedList.GetItems())
			actualJSON, _ := json.Marshal(test.into.GetItems())
			assert.JSONEq(t, string(expectedJSON), string(actualJSON))
		})
	}
}

type testKubernetesObject struct {
	metav1.TypeMeta `json:",inline"`
	Metadata        metav1.ObjectMeta  `json:"metadata"`
	Spec            TestResourceSpec   `json:"spec"`
	Status          TestResourceStatus `json:"status"`
}

func TestMarshalJSONPatch(t *testing.T) {
	tests := []struct {
		name          string
		patch         resource.PatchRequest
		expectedJSON  []byte
		expectedError error
	}{
		{
			name:          "empty request",
			patch:         resource.PatchRequest{},
			expectedJSON:  []byte("null"),
			expectedError: nil,
		},
		{
			name: "zero-length operations",
			patch: resource.PatchRequest{
				Operations: []resource.PatchOperation{},
			},
			expectedJSON:  []byte("[]"),
			expectedError: nil,
		},
		{
			name: "try to replace entire metadata object",
			patch: resource.PatchRequest{
				Operations: []resource.PatchOperation{
					{
						Path:      "/metadata",
						Operation: resource.PatchOpReplace,
					},
				},
			},
			expectedJSON:  nil,
			expectedError: fmt.Errorf("cannot patch entire metadata object"),
		},
		{
			name: "non-kubernetes metadata keys",
			patch: resource.PatchRequest{
				Operations: []resource.PatchOperation{
					{
						Path:      "/metadata/createdBy",
						Operation: resource.PatchOpReplace,
						Value:     "foo",
					}, {
						Path:      "/metadata/updateTimestamp",
						Operation: resource.PatchOpAdd,
						Value:     "2026-01-02T03:04:05Z",
					},
				},
			},
			expectedJSON: []byte(`[
						{"path":"/metadata/annotations/grafana.app~1createdBy","op":"add","value":"foo"},
						{"path":"/metadata/annotations/grafana.app~1updatedTimestamp","op":"add","value":"2026-01-02T03:04:05Z"}]`),
			expectedError: nil,
		},
		{
			name: "mixed metadata",
			patch: resource.PatchRequest{
				Operations: []resource.PatchOperation{
					{
						Path:      "/metadata/createdBy",
						Operation: resource.PatchOpReplace,
						Value:     "foo",
					}, {
						Path:      "/metadata/finalizers",
						Operation: resource.PatchOpAdd,
						Value:     "bar",
					},
				},
			},
			expectedJSON: []byte(`[
						{"path":"/metadata/annotations/grafana.app~1createdBy","op":"add","value":"foo"},
						{"path":"/metadata/finalizers","op":"add","value":"bar"}]`),
			expectedError: nil,
		},
		{
			name: "custom metadata keys are rejected",
			patch: resource.PatchRequest{
				Operations: []resource.PatchOperation{
					{
						Path:      "/metadata/customKey",
						Operation: resource.PatchOpReplace,
						Value:     "bar",
					},
				},
			},
			expectedJSON:  nil,
			expectedError: errors.New("cannot patch /metadata/customKey: not an ObjectMeta field; patch /metadata/annotations/<key> instead"),
		},
		{
			name: "extraFields is rejected",
			patch: resource.PatchRequest{
				Operations: []resource.PatchOperation{
					{
						Path:      "/metadata/extraFields/generation",
						Operation: resource.PatchOpReplace,
						Value:     "12345",
					},
				},
			},
			expectedJSON:  nil,
			expectedError: errors.New("cannot patch /metadata/extraFields/generation: not an ObjectMeta field; patch /metadata/annotations/<key> instead"),
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			actual, err := marshalJSONPatch(test.patch)
			assert.Equal(t, test.expectedError, err)
			if test.expectedJSON == nil {
				assert.Nil(t, actual)
			} else {
				assert.JSONEq(t, string(test.expectedJSON), string(actual))
			}
		})
	}
}

type TestResourceObject struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata"`
	Spec              TestResourceSpec   `json:"spec"`
	Status            TestResourceStatus `json:"status"`
}

type TestResourceSpec struct {
	StringField string                  `json:"stringField"`
	IntField    int64                   `json:"intField"`
	FloatField  float64                 `json:"floatField"`
	ObjectSlice []TestResourceSpecInner `json:"objectSlice"`
}

type TestResourceSpecInner struct {
	Foo string            `json:"foo"`
	Bar map[string]string `json:"bar"`
}

type TestResourceStatus struct {
}

func (tro *TestResourceObject) GetCustomField1() string {
	if tro.ObjectMeta.Annotations == nil {
		return ""
	}
	return tro.ObjectMeta.Annotations["customField1"]
}

func (tro *TestResourceObject) SetCustomField1(val string) {
	if tro.ObjectMeta.Annotations == nil {
		tro.ObjectMeta.Annotations = make(map[string]string)
	}
	tro.ObjectMeta.Annotations["customField1"] = val
}

func (tro *TestResourceObject) GetCustomField2() string {
	if tro.ObjectMeta.Annotations == nil {
		return ""
	}
	return tro.ObjectMeta.Annotations["customField2"]
}

func (tro *TestResourceObject) SetCustomField2(val string) {
	if tro.ObjectMeta.Annotations == nil {
		tro.ObjectMeta.Annotations = make(map[string]string)
	}
	tro.ObjectMeta.Annotations["customField2"] = val
}

func (tro *TestResourceObject) GetSpec() any {
	return tro.Spec
}

func (tro *TestResourceObject) SetSpec(spec any) error {
	if cast, ok := spec.(TestResourceSpec); ok {
		tro.Spec = cast
	}
	return fmt.Errorf("wrong type for spec")
}

func (tro *TestResourceObject) DeepCopyObject() runtime.Object {
	return resource.CopyObject(tro)
}

type TestResourceObjectList struct {
	metav1.TypeMeta
	metav1.ListMeta
	Items []TestResourceObject
}

func (o *TestResourceObjectList) DeepCopyObject() runtime.Object {
	cpy := &TestResourceObjectList{
		TypeMeta: o.TypeMeta,
		Items:    make([]TestResourceObject, len(o.Items)),
	}
	o.ListMeta.DeepCopyInto(&cpy.ListMeta)
	for i := 0; i < len(o.Items); i++ {
		if item, ok := o.Items[i].DeepCopyObject().(*TestResourceObject); ok {
			cpy.Items[i] = *item
		}
	}
	return cpy
}

func (o *TestResourceObjectList) GetItems() []runtime.Object {
	items := make([]runtime.Object, len(o.Items))
	for i := 0; i < len(o.Items); i++ {
		items[i] = &o.Items[i]
	}
	return items
}

func (o *TestResourceObjectList) SetItems(items []runtime.Object) {
	o.Items = make([]TestResourceObject, len(items))
	for i := range items {
		o.Items[i] = *items[i].(*TestResourceObject)
	}
}

func TestRawToListWithParserItemTypeMeta(t *testing.T) {
	parse := func(raw []byte) (runtime.Object, error) {
		obj := &resource.UntypedObject{}
		return obj, resource.ReadJSON(bytes.NewReader(raw), obj)
	}
	raw := []byte(`{"apiVersion":"a.ext.grafana.app/v1","kind":"FooList","metadata":{},"items":[
		{"metadata":{"name":"a"},"spec":{"title":"A"}},
		{"apiVersion":"a.ext.grafana.app/v2","kind":"Bar","metadata":{"name":"b"}}
	]}`)

	list := &resource.UntypedList{}
	require.NoError(t, rawToListWithParser(raw, list, parse))
	items := list.GetItems()
	require.Len(t, items, 2)
	// Kubernetes omits apiVersion and kind from the items of a typed list: they take the list's.
	first := items[0].(*resource.UntypedObject)
	assert.Equal(t, "a.ext.grafana.app/v1, Kind=Foo", first.GroupVersionKind().String())
	assert.Equal(t, "a", first.GetName())
	assert.Equal(t, map[string]any{"title": "A"}, first.Spec)
	// An item's own apiVersion and kind are kept.
	assert.Equal(t, "a.ext.grafana.app/v2, Kind=Bar", items[1].GetObjectKind().GroupVersionKind().String())

	// Without a <Kind>List kind, items are parsed as they are.
	err := rawToListWithParser([]byte(`{"kind":"Status","items":[{"metadata":{"name":"a"}}]}`), &resource.UntypedList{}, parse)
	assert.ErrorContains(t, err, "error reading apiVersion")
}

func TestWithTypeMetaPreservesValues(t *testing.T) {
	for _, tc := range []struct{ raw, want string }{
		{`{}`, `{"apiVersion":"g/v1","kind":"Thing"}`},
		{` { "apiVersion":null,"kind":"" } `, `{"apiVersion":null,"kind":""}`},
		{`{"apiVersion":"other/v2","spec":{"kind":"Nested"}}`, `{"apiVersion":"other/v2","kind":"Thing","spec":{"kind":"Nested"}}`},
		{`{"kind":"Other","spec":{"n":1234567890123456789}}`, `{"apiVersion":"g/v1","kind":"Other","spec":{"n":1234567890123456789}}`},
	} {
		got := withTypeMeta([]byte(tc.raw), "g/v1", "Thing")
		// Compare JSON without converting large numbers to floating point.
		var expected, actual map[string]jsontext.Value
		require.NoError(t, jsonv2.Unmarshal([]byte(tc.want), &expected))
		require.NoError(t, jsonv2.Unmarshal(got, &actual))
		require.Equal(t, expected, actual)
	}
	for _, raw := range []string{`null`, `[]`, `{"kind":`, `{"kind":"A","kind":"B"}`} {
		got := withTypeMeta([]byte(raw), "g/v1", "Thing")
		require.Equal(t, raw, string(got))
	}
}
