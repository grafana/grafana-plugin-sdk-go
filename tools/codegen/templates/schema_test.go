package templates

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWriteSchema_Resource(t *testing.T) {
	md := SchemaMetadata{
		Package: "v1", Group: "foo.grafana.app", Version: "v1", Kind: "FooBar",
		Resource: "foo-bars", Namespaced: true, FuncPrefix: "FooBar",
	}

	t.Run("namespaced", func(t *testing.T) {
		var b bytes.Buffer
		require.NoError(t, WriteSchema(md, &b))
		assert.Contains(t, b.String(), `resource.WithResource("foo-bars"), resource.WithNamespaced(true)`)
	})

	t.Run("cluster-scoped", func(t *testing.T) {
		md := md
		md.Namespaced = false
		var b bytes.Buffer
		require.NoError(t, WriteSchema(md, &b))
		assert.Contains(t, b.String(), `resource.WithResource("foo-bars"), resource.WithNamespaced(false)`)
	})
}
