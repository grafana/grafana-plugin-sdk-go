package templates

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWriteKind_Resource(t *testing.T) {
	md := KindMetadata{
		Package: "v1", Group: "foo.grafana.app", Version: "v1", Kind: "FooBar",
		Resource: "foo-bars", ClusterScoped: false, FuncPrefix: "FooBar",
	}

	t.Run("namespaced", func(t *testing.T) {
		var b bytes.Buffer
		require.NoError(t, WriteKind(md, &b))
		assert.Contains(t, b.String(), `Resource: "foo-bars"`)
		assert.NotContains(t, b.String(), "FooBarSchema(")
		assert.Contains(t, b.String(), `ClusterScoped: false`)
	})

	t.Run("cluster-scoped", func(t *testing.T) {
		md := md
		md.ClusterScoped = true
		var b bytes.Buffer
		require.NoError(t, WriteKind(md, &b))
		assert.Contains(t, b.String(), `ClusterScoped: true`)
	})
}
