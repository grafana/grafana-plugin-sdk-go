// Package conversiontest checks version conversions using complete unstructured objects.
package conversiontest

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"maps"
	"os"
	"reflect"
	"slices"
	"testing"

	"github.com/google/go-cmp/cmp"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

// Converter is implemented by *conversion.Converter.
type Converter interface {
	Convert(context.Context, map[string]any, string) (map[string]any, []string, error)
}

// Load reads one JSON fixture, preserving integer values as int64.
func Load(tb testing.TB, path string) map[string]any {
	tb.Helper()
	data, err := os.ReadFile(path) // #nosec G304 -- test fixture selected by the caller
	if err != nil {
		tb.Fatal(err)
	}
	u := &unstructured.Unstructured{}
	if err = json.Unmarshal(data, u); err != nil {
		tb.Fatalf("read %s: %v", path, err)
	}
	return u.Object
}

// RoundTrip checks each expected object in order, then retraces the same
// versions back to the exact starting object. Pass fixtures only once.
func RoundTrip(tb testing.TB, c Converter, start map[string]any, versions ...map[string]any) {
	tb.Helper()
	if len(versions) == 0 {
		tb.Fatal("RoundTrip requires at least two versions")
	}
	path := make([]map[string]any, 0, 2*len(versions))
	path = append(path, versions...)
	for i := len(versions) - 2; i >= 0; i-- {
		path = append(path, versions[i])
	}
	Check(tb, c, start, append(path, start)...)
}

// Check converts through the given sequence once. For a lossy round trip,
// supply the expected object in the starting version as the last fixture.
func Check(tb testing.TB, c Converter, start map[string]any, expected ...map[string]any) {
	tb.Helper()
	if err := check(tb.Context(), c, start, expected); err != nil {
		tb.Fatal(err)
	}
}

func check(ctx context.Context, c Converter, start map[string]any, expected []map[string]any) error {
	if start == nil || len(expected) == 0 {
		return fmt.Errorf("conversion requires a start and at least one expected object")
	}
	current := start
	for i, want := range expected {
		if want == nil {
			return fmt.Errorf("step %d: missing expected object", i+1)
		}
		src := (&unstructured.Unstructured{Object: current}).GroupVersionKind()
		dst := (&unstructured.Unstructured{Object: want}).GroupVersionKind()
		if src.GroupKind() != dst.GroupKind() || src.Version == "" || dst.Version == "" || src.Kind == "" || src.Version == dst.Version {
			return fmt.Errorf("step %d: expected distinct versions of one kind, got %s and %s", i+1, src, dst)
		}
		got, _, err := c.Convert(ctx, current, dst.Version)
		if err != nil {
			return fmt.Errorf("step %d: %s to %s: %w", i+1, src, dst.Version, err)
		}
		if got == nil {
			return fmt.Errorf("step %d: %s to %s returned nil", i+1, src, dst.Version)
		}
		if diff := objectDiff(want, got); diff != "" {
			return fmt.Errorf("step %d: %s to %s (-want +got):\n%s", i+1, src, dst.Version, diff)
		}
		current = got
	}
	return nil
}

// Compare secure references exactly, but never print their contents in a test log.
func objectDiff(want, got map[string]any) string {
	if reflect.DeepEqual(want, got) {
		return ""
	}
	w, g := maps.Clone(want), maps.Clone(got)
	ws, wok := w["secure"]
	gs, gok := g["secure"]
	delete(w, "secure")
	delete(g, "secure")
	diff := cmp.Diff(w, g)
	if wok != gok || !reflect.DeepEqual(ws, gs) {
		keys := func(v any) []string { m, _ := v.(map[string]any); return slices.Sorted(maps.Keys(m)) }
		diff += fmt.Sprintf("secure differs (values hidden): want keys %q, got %q", keys(ws), keys(gs))
	}
	return diff
}
