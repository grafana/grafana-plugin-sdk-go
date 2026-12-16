package templates

import (
	"github.com/stretchr/testify/require"
	"testing"
)

func TestGoValuePreservesExtensionStrings(t *testing.T) {
	value := map[string]any{"headers": []any{map[string]any{"name": "X-Type", "content": "interface{} {{.SecureJsonData.token}}"}}}
	require.Equal(t, `map[string]any{"headers":[]any{map[string]any{"content":"interface{} {{.SecureJsonData.token}}","name":"X-Type"}}}`, goValue(value))
}
