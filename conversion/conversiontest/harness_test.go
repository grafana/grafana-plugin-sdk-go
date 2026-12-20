package conversiontest

import (
	"context"
	"errors"
	"maps"
	"reflect"
	"testing"

	"github.com/stretchr/testify/require"
)

type testConverter struct {
	path []string
	last map[string]any
}

func (c *testConverter) Convert(_ context.Context, in map[string]any, version string) (map[string]any, []string, error) {
	if c.last != nil && reflect.ValueOf(in).Pointer() != reflect.ValueOf(c.last).Pointer() {
		return nil, nil, errors.New("did not use the previous result")
	}
	c.path = append(c.path, version)
	c.last = maps.Clone(in)
	c.last["apiVersion"] = "example.test/" + version
	return c.last, nil, nil
}

func fixture(version string) map[string]any {
	return map[string]any{"apiVersion": "example.test/" + version, "kind": "Thing"}
}

func TestRoundTrip(t *testing.T) {
	c := &testConverter{}
	RoundTrip(t, c, fixture("v1"), fixture("v2"), fixture("v3"))
	require.Equal(t, []string{"v2", "v3", "v2", "v1"}, c.path)
}

func TestMismatch(t *testing.T) {
	c := &testConverter{}
	want := fixture("v3")
	want["spec"] = map[string]any{"retries": int64(0)}
	want["secure"] = map[string]any{"token": map[string]any{"create": "private-value"}}
	err := check(t.Context(), c, fixture("v1"), []map[string]any{fixture("v2"), want})
	require.ErrorContains(t, err, "step 2")
	require.ErrorContains(t, err, "retries")
	require.ErrorContains(t, err, "token")
	require.NotContains(t, err.Error(), "private-value")
	require.NotEmpty(t, objectDiff(map[string]any{"secure": nil}, map[string]any{}))
}

func TestInvalidPath(t *testing.T) {
	other := fixture("v2")
	other["kind"] = "Other"
	for _, path := range [][]map[string]any{nil, {nil}, {fixture("v1")}, {other}} {
		require.Error(t, check(t.Context(), &testConverter{}, fixture("v1"), path))
	}
}
