package env

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestStandaloneAddress(t *testing.T) {
	require.Equal(t, "GF_PLUGIN_GRPC_ADDRESS_GRAFANA_TEST_DATASOURCE", StandaloneAddress("grafana-test-datasource"))
}
