package widgets

import (
	"testing"

	"github.com/grafana/grafana-app-sdk/plugin"
)

func TestCount(t *testing.T) {
	if Count(plugin.BuildClientGenerator("kubeconfig")) > 1 {
		t.Fatal("more than one generator")
	}
}
