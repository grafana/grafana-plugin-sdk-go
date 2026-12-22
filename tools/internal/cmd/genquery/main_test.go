package main

import (
	"os"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSharedQuerySchemas(t *testing.T) {
	data, err := os.ReadFile("../../../codegen/cuekind/query.cue")
	require.NoError(t, err)
	want, err := generate(data)
	require.NoError(t, err)
	got, err := os.ReadFile("../../../../openapi/query_gen.json")
	require.NoError(t, err)
	require.JSONEq(t, string(want), string(got), "run mage kinds to regenerate the shared query schemas")
}
