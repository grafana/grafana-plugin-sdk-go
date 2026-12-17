package resource

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestNewSimpleSchema(t *testing.T) {
	t.Run("no options", func(t *testing.T) {
		sch := NewSimpleSchema("g", "v", &TypedSpecObject[any]{}, &TypedList[*TypedSpecObject[any]]{})
		assert.Equal(t, "g", sch.Group())
		assert.Equal(t, "v", sch.Version())
		assert.Equal(t, "TypedSpecObject[interface {}]", sch.Kind())
		assert.Equal(t, "typedspecobject[interface {}]s", sch.Resource())
		assert.True(t, sch.Namespaced(), "namespaced by default")
		assert.Equal(t, &TypedSpecObject[any]{}, sch.ZeroValue())
	})

	t.Run("with kind", func(t *testing.T) {
		sch := NewSimpleSchema("g", "v", &TypedSpecObject[any]{}, &TypedList[*TypedSpecObject[any]]{}, WithKind("Obj"))
		assert.Equal(t, "g", sch.Group())
		assert.Equal(t, "v", sch.Version())
		assert.Equal(t, "Obj", sch.Kind())
		assert.Equal(t, "objs", sch.Resource())
		assert.Equal(t, &TypedSpecObject[any]{}, sch.ZeroValue())
	})

	t.Run("cluster-scoped", func(t *testing.T) {
		sch := NewSimpleSchema("g", "v", &TypedSpecObject[any]{}, &TypedList[*TypedSpecObject[any]]{}, WithNamespaced(false))
		assert.False(t, sch.Namespaced())
	})
}

func TestSimpleSchema_Resource(t *testing.T) {
	newSchema := func(opts ...SimpleSchemaOption) *SimpleSchema {
		return NewSimpleSchema("g", "v", &TypedSpecObject[any]{}, &TypedList[*TypedSpecObject[any]]{}, opts...)
	}

	t.Run("defaults to lowercased kind plus s", func(t *testing.T) {
		assert.Equal(t, "objs", newSchema(WithKind("Obj")).Resource())
	})

	t.Run("with resource", func(t *testing.T) {
		assert.Equal(t, "foo-bars", newSchema(WithKind("FooBar"), WithResource("foo-bars")).Resource())
	})

	t.Run("kind group version resource uses resource", func(t *testing.T) {
		k := Kind{Schema: newSchema(WithKind("FooBar"), WithResource("foo-bars"))}
		assert.Equal(t, "foo-bars", k.GroupVersionResource().Resource)
		k = Kind{Schema: newSchema(WithKind("FooBar"))}
		assert.Equal(t, "foobars", k.GroupVersionResource().Resource)
	})
}

func TestSimpleSchema_ZeroValue(t *testing.T) {
	// Test that the ZeroValue returns a copy of the original, not the original
	orig := TypedSpecObject[string]{
		Spec: "a",
	}
	sch := NewSimpleSchema("g", "v", &orig, &TypedList[*TypedSpecObject[string]]{})
	zv := sch.ZeroValue()
	cast, ok := zv.(*TypedSpecObject[string])
	assert.True(t, ok)
	assert.Equal(t, orig, *cast)
	cast.Spec = "b"
	assert.NotEqual(t, orig, *cast)
}
