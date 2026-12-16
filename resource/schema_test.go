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
		assert.Equal(t, "typedspecobject[interface {}]s", sch.Plural())
		assert.Equal(t, &TypedSpecObject[any]{}, sch.ZeroValue())
	})

	t.Run("with kind", func(t *testing.T) {
		sch := NewSimpleSchema("g", "v", &TypedSpecObject[any]{}, &TypedList[*TypedSpecObject[any]]{}, WithKind("Obj"))
		assert.Equal(t, "g", sch.Group())
		assert.Equal(t, "v", sch.Version())
		assert.Equal(t, "Obj", sch.Kind())
		assert.Equal(t, "objs", sch.Plural())
		assert.Equal(t, &TypedSpecObject[any]{}, sch.ZeroValue())
	})

	t.Run("with plural", func(t *testing.T) {
		sch := NewSimpleSchema("g", "v", &TypedSpecObject[any]{}, &TypedList[*TypedSpecObject[any]]{}, WithKind("Obj"), WithPlural("plural"))
		assert.Equal(t, "g", sch.Group())
		assert.Equal(t, "v", sch.Version())
		assert.Equal(t, "Obj", sch.Kind())
		assert.Equal(t, "plural", sch.Plural())
		assert.Equal(t, &TypedSpecObject[any]{}, sch.ZeroValue())
	})
}

func TestSimpleSchema_Resource(t *testing.T) {
	newSchema := func(opts ...SimpleSchemaOption) *SimpleSchema {
		return NewSimpleSchema("g", "v", &TypedSpecObject[any]{}, &TypedList[*TypedSpecObject[any]]{}, opts...)
	}

	t.Run("defaults to lowercased kind plus s without plural", func(t *testing.T) {
		assert.Equal(t, "objs", newSchema(WithKind("Obj")).Resource())
	})

	t.Run("defaults to lowercased plural", func(t *testing.T) {
		sch := newSchema(WithKind("Obj"), WithPlural("Things"))
		assert.Equal(t, "things", sch.Resource())
		assert.Equal(t, "Things", sch.Plural(), "Plural is unchanged")
	})

	t.Run("with resource differs from plural", func(t *testing.T) {
		sch := newSchema(WithKind("FooBar"), WithPlural("foo_bars"), WithResource("foo-bars"))
		assert.Equal(t, "foo-bars", sch.Resource())
		assert.Equal(t, "foo_bars", sch.Plural(), "Plural is unchanged")
	})

	t.Run("kind group version resource uses resource", func(t *testing.T) {
		k := Kind{Schema: newSchema(WithKind("FooBar"), WithPlural("foo_bars"), WithResource("foo-bars"))}
		assert.Equal(t, "foo-bars", k.GroupVersionResource().Resource)
		k = Kind{Schema: newSchema(WithKind("FooBar"), WithPlural("FooBars"))}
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
