package apiclient

import (
	"encoding/json"
	"fmt"
	"io"
	"testing"
	"time"

	"github.com/grafana/grafana-plugin-sdk-go/v3/resource"
	"github.com/stretchr/testify/assert"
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
				ListMeta: metav1.ListMeta{
					ResourceVersion:    completeList.Metadata.ResourceVersion,
					Continue:           completeList.Metadata.Continue,
					RemainingItemCount: completeList.Metadata.RemainingItemCount,
				},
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
						Path:      "/metadata/customKey",
						Operation: resource.PatchOpReplace,
						Value:     "bar",
					}, {
						Path:      "/metadata/updateTimestamp",
						Operation: resource.PatchOpAdd,
						Value:     "2026-01-02T03:04:05Z",
					},
				},
			},
			expectedJSON: []byte(`[
						{"path":"/metadata/annotations/grafana.app~1createdBy","op":"add","value":"foo"},
						{"path":"/metadata/annotations/grafana.com~1customKey","op":"add","value":"bar"},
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
			name: "using extraFields",
			patch: resource.PatchRequest{
				Operations: []resource.PatchOperation{
					{
						Path:      "/metadata/extraFields/generation",
						Operation: resource.PatchOpReplace,
						Value:     "12345",
					}, {
						Path:      "/metadata/extraFields/managedFields/manager",
						Operation: resource.PatchOpReplace,
						Value:     "new",
					},
				},
			},
			expectedJSON: []byte(`[
						{"path":"/metadata/generation","op":"replace","value":"12345"},
						{"path":"/metadata/managedFields/manager","op":"replace","value":"new"}]`),
			expectedError: nil,
		},
		{
			name: "try to replace entire metadata/extraFields object",
			patch: resource.PatchRequest{
				Operations: []resource.PatchOperation{
					{
						Path:      "/metadata/extraFields",
						Operation: resource.PatchOpReplace,
					},
				},
			},
			expectedJSON:  nil,
			expectedError: fmt.Errorf("cannot patch entire extraFields, please patch fields in extraFields instead"),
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

type TestCodec struct {
	ReadFunc  func(reader io.Reader, object runtime.Object) error
	WriteFunc func(writer io.Writer, object runtime.Object) error
}

func (tc *TestCodec) Read(reader io.Reader, object runtime.Object) error {
	if tc.ReadFunc != nil {
		return tc.ReadFunc(reader, object)
	}
	return nil
}

func (tc *TestCodec) Write(writer io.Writer, object runtime.Object) error {
	if tc.WriteFunc != nil {
		return tc.WriteFunc(writer, object)
	}
	return nil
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

func (tro *TestResourceObject) GetSubresources() map[string]any {
	return map[string]any{
		"status": tro.Status,
	}
}

func (tro *TestResourceObject) GetSubresource(name string) (any, bool) {
	if name == "status" {
		return tro.Status, true
	}
	return nil, false
}

func (tro *TestResourceObject) SetSubresource(name string, value any) error {
	if name != "status" {
		return fmt.Errorf("unknown subresource")
	}
	if cast, ok := value.(TestResourceStatus); ok {
		tro.Status = cast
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
