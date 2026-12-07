//go:build grafana_no_jaeger_remote

package tracerprovider

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRemoteSamplerDisabled(t *testing.T) {
	sampler, err := newOtelSampler(SamplerOptions{SamplerType: SamplerTypeRemote, Param: 1})
	require.Nil(t, sampler)
	require.ErrorContains(t, err, "remote sampling is disabled by the grafana_no_jaeger_remote build tag")
	require.ErrorContains(t, err, "rebuild without this tag")
}
