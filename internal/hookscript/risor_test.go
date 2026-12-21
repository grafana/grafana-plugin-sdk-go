package hookscript

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestStepLimitPerRun(t *testing.T) {
	run, err := Compile(`object.items.find(x => x != null) == null`, Validation)
	require.NoError(t, err)
	object := map[string]any{"items": make([]any, 10_001)}
	vars := map[string]any{"object": object, "oldObject": nil, "operation": "CREATE", "version": "v1"}
	_, err = run(t.Context(), vars)
	require.ErrorContains(t, err, "10000 steps")

	object["items"] = []any{nil}
	result, err := run(t.Context(), vars)
	require.NoError(t, err)
	require.Equal(t, true, result)
}
