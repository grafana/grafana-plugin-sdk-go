package templates

import (
	"github.com/stretchr/testify/require"
	"testing"
)

func TestManifestPreservesExtensionStrings(t *testing.T) {
	value := map[string]any{"headers": []any{map[string]any{"name": "X-Type", "content": "interface{} {{.SecureJsonData.token}}"}}}
	require.JSONEq(t, `{"headers":[{"content":"interface{} {{.SecureJsonData.token}}","name":"X-Type"}]}`, ManifestGoFileMetadata{}.ToJSONString(value))
}
