package jennies

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/codegen"
)

func TestResponseType(t *testing.T) {
	goKind := func(name string, enabled bool) codegen.VersionedKind {
		kind := codegen.VersionedKind{Kind: name, MachineName: strings.ToLower(name)}
		kind.Codegen.Go.Enabled = enabled
		return kind
	}
	version := &codegen.Version{Name: "v1", Kinds: []codegen.VersionedKind{goKind("Thing", true), goKind("Other", true), goKind("NoGo", false)}}

	t.Run("a route generates its response type", func(t *testing.T) {
		got, err := responseType(version, codegen.CustomRoute{OperationID: "addStar"})
		require.NoError(t, err)
		assert.Equal(t, "AddStarResponse", got)
	})
	t.Run("a route returns the type of a kind, which it does not generate", func(t *testing.T) {
		got, err := responseType(version, codegen.CustomRoute{OperationID: "getLatest", ResponseKind: "Thing"})
		require.NoError(t, err)
		assert.Equal(t, "Thing", got)
	})
	t.Run("a kind that does not generate Go has no type to return", func(t *testing.T) {
		_, err := responseType(version, codegen.CustomRoute{OperationID: "getLatest", ResponseKind: "NoGo"})
		require.ErrorContains(t, err, "does not generate Go code")
	})
}
