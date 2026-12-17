package resource

import (
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

var _ Schema = &Kind{}

// Kind is the Schema of a kind. Objects of every kind are read and written as JSON with
// ReadJSON and WriteJSON.
type Kind struct {
	Schema
}

// NewIdentityObject creates an object of this kind with its namespace, name,
// and resource version set. Other fields retain the kind's zero values.
func (k Kind) NewIdentityObject(id Identifier, resourceVersion string) (runtime.Object, error) {
	obj := k.ZeroValue()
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

// GroupVersion is a convenience method that assembles a schema.GroupVersion from Group() and Version()
func (k Kind) GroupVersion() schema.GroupVersion {
	if k.Schema == nil {
		return schema.GroupVersion{}
	}
	return schema.GroupVersion{
		Group:   k.Group(),
		Version: k.Version(),
	}
}

// GroupVersionKind is a convenience method that assembles a schema.GroupVersionKind from Group(), Version(), and Kind()
func (k Kind) GroupVersionKind() schema.GroupVersionKind {
	if k.Schema == nil {
		return schema.GroupVersionKind{}
	}
	return schema.GroupVersionKind{
		Group:   k.Group(),
		Version: k.Version(),
		Kind:    k.Kind(),
	}
}

// GroupResource returns the API group and resource name across versions.
func (k Kind) GroupResource() schema.GroupResource {
	return k.GroupVersionResource().GroupResource()
}

// GroupVersionResource is a convenience method that assembles a schema.GroupVersionResource from Group(), Version(), and Resource()
func (k Kind) GroupVersionResource() schema.GroupVersionResource {
	if k.Schema == nil {
		return schema.GroupVersionResource{}
	}

	return schema.GroupVersionResource{
		Group:    k.Group(),
		Version:  k.Version(),
		Resource: k.Resource(),
	}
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
	// TODO: this should be a pointer copy without too much new allocation, but let's double-check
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
