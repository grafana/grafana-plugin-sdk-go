package plugin

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/grafana/grafana-plugin-sdk-go/v3/logging"
	sdkmanifest "github.com/grafana/grafana-plugin-sdk-go/v3/manifest"
)

type warningLogger struct {
	logging.NoOpLogger
	warnings []string
}

func (l *warningLogger) Warn(msg string, args ...any) {
	l.warnings = append(l.warnings, fmt.Sprint(append([]any{msg}, args...)...))
}

func TestWarnRegistration(t *testing.T) {
	logger := &warningLogger{}
	previous := logging.DefaultLogger
	logging.DefaultLogger = logger
	t.Cleanup(func() { logging.DefaultLogger = previous })

	kind := sdkmanifest.KindDefinition{Versions: map[string]sdkmanifest.VersionedKindDefinition{"v1": {}}}
	versions := []sdkmanifest.VersionDefinition{{Name: "v1", Served: true}}
	warnRegistration([]sdkmanifest.GroupDefinition{
		{Group: "good.grafana.app", Versions: versions, Kinds: map[string]sdkmanifest.KindDefinition{"Widget": kind}},
		{Group: "bad.grafana.app", Versions: versions, Kinds: map[string]sdkmanifest.KindDefinition{"Status": kind}},
	})
	require.Len(t, logger.warnings, 1)
	require.Contains(t, logger.warnings[0], "Grafana cannot register this API group")
	require.Contains(t, logger.warnings[0], "bad.grafana.app")
	require.Contains(t, logger.warnings[0], "kind Status")
}
