package resource

import (
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
)

var _ runtime.Object = &UnstructuredWrapper{}

// UnstructuredWrapper wraps unstructured.Unstructured with typed-object spec methods
type UnstructuredWrapper struct {
	*unstructured.Unstructured `json:",inline"`
}

// NewUnstructuredWrapper creates a new UnstructuredWrapper wrapping the provided unstructured.Unstructured resource
func NewUnstructuredWrapper(obj *unstructured.Unstructured) *UnstructuredWrapper {
	return &UnstructuredWrapper{obj}
}

// UnwrapObject returns the native dynamic object.
func (u *UnstructuredWrapper) UnwrapObject() runtime.Object { return u.Unstructured }

func (u *UnstructuredWrapper) GetSpec() any {
	return u.Object["spec"]
}

func (u *UnstructuredWrapper) SetSpec(a any) error {
	u.Object["spec"] = a
	return nil
}

func (u *UnstructuredWrapper) DeepCopyObject() runtime.Object {
	uns := unstructured.Unstructured{}
	u.DeepCopyInto(&uns)
	return &UnstructuredWrapper{&uns}
}
