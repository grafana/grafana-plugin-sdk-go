package templates

import (
	"bytes"
	"go/format"
	"testing"

	"github.com/stretchr/testify/require"

	sdkapp "github.com/grafana/grafana-plugin-sdk-go/v3/app"
)

func TestManifestGoPreservesAdditionalBindings(t *testing.T) {
	var out bytes.Buffer
	err := WriteManifestGoFile(ManifestGoFileMetadata{
		Package: "manifestdata",
		ManifestData: sdkapp.GroupDefinition{
			RoleBindings: &sdkapp.ManifestRoleBindings{
				Additional: map[string][]string{"team": {"viewer", "editor"}},
			},
		},
	}, &out)
	require.NoError(t, err)
	formatted, err := format.Source(out.Bytes())
	require.NoError(t, err)
	require.Contains(t, string(formatted), `"team": {"viewer", "editor"}`)
}
