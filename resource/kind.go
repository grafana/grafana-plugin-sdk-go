package resource

import (
	"fmt"

	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

// Kind describes one version of a resource. The zero value of ClusterScoped
// selects namespaced resources. Each factory must return a fresh object.
type Kind struct {
	Group   string
	Version string
	Kind    string
	// Resource is the explicit URL segment, such as "widgets" or "app".
	Resource         string
	ClusterScoped    bool
	SelectableFields []SelectableField
	NewObject        func() runtime.Object
	NewList          func() ListObject
}

// SelectableField extracts the value for a field selector.
type SelectableField struct {
	FieldSelector  string
	FieldValueFunc func(runtime.Object) (string, error)
}

// NewIdentityObject creates an object of this kind with its namespace, name,
// and resource version set. Other fields retain the kind's zero values.
func (k Kind) NewIdentityObject(id Identifier, resourceVersion string) (runtime.Object, error) {
	if k.NewObject == nil {
		return nil, fmt.Errorf("kind %q requires NewObject", k.Kind)
	}
	obj := k.NewObject()
	m, err := meta.Accessor(obj)
	if err != nil {
		return nil, err
	}
	obj.GetObjectKind().SetGroupVersionKind(k.GroupVersionKind())
	m.SetNamespace(id.Namespace)
	m.SetName(id.Name)
	m.SetResourceVersion(resourceVersion)
	return obj, nil
}

// GroupVersion identifies the API version.
func (k Kind) GroupVersion() schema.GroupVersion {
	return schema.GroupVersion{Group: k.Group, Version: k.Version}
}

// GroupVersionKind identifies the object type.
func (k Kind) GroupVersionKind() schema.GroupVersionKind {
	return k.GroupVersion().WithKind(k.Kind)
}

// GroupResource identifies the resource across versions.
func (k Kind) GroupResource() schema.GroupResource {
	return k.GroupVersionResource().GroupResource()
}

// GroupVersionResource identifies the resource URL.
func (k Kind) GroupVersionResource() schema.GroupVersionResource {
	return k.GroupVersion().WithResource(k.Resource)
}

type TypedList[T runtime.Object] struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata"`
	Items           []T `json:"items"`
}

// DeepCopyObject creates a copy of the list
// nolint:revive
func (t *TypedList[T]) DeepCopyObject() runtime.Object {
	cpy := &TypedList[T]{
		TypeMeta: t.TypeMeta,
		Items:    make([]T, len(t.Items)),
	}
	t.DeepCopyInto(&cpy.ListMeta)
	for i := 0; i < len(t.Items); i++ {
		cpy.Items[i], _ = t.Items[i].DeepCopyObject().(T)
	}
	return cpy
}

func (t *TypedList[T]) GetItems() []runtime.Object {
	tmp := make([]runtime.Object, len(t.Items))
	for i := 0; i < len(t.Items); i++ {
		tmp[i] = t.Items[i]
	}
	return tmp
}

func (t *TypedList[T]) SetItems(items []runtime.Object) {
	t.Items = make([]T, len(items))
	for i := 0; i < len(t.Items); i++ {
		cast, ok := items[i].(T)
		if !ok {
			// Not compatible, skip the item
			continue
		}
		t.Items[i] = cast
	}
}
