package main

import (
	"bytes"
	"testing"

	"cuelang.org/go/cue/cuecontext"
	"github.com/stretchr/testify/require"
)

func TestPluginConfigGo(t *testing.T) {
	ctx := cuecontext.New()
	v := ctx.CompileString(`
 #Percent: int & >=0 & <=100
 propertyX: #Percent | *50
 watcher: intervalMinutes: *3 | (int & >0 & <=100)
 enabled: *false | bool
 url: string
 retry?: int & >=0
 label: *"a \"quoted\" value" | string
 `)
	require.NoError(t, v.Err())
	g, err := generatePluginConfig(v)
	require.NoError(t, err)
	var out bytes.Buffer
	g.writeTo(&out)
	for _, want := range []string{
		"PropertyX int `default:\"50\"`",
		"Enabled bool `default:\"false\"`",
		"Url string `required:\"true\"`",
		"Retry *int",
		"cfg.Retry != nil && *cfg.Retry < 0",
		"cfg.Watcher.IntervalMinutes <= 0",
		"cfg.PropertyX > 100",
		"Label string `default:\"a \\\"quoted\\\" value\"`",
	} {
		require.Contains(t, out.String(), want)
	}
}

func TestPluginConfigErrors(t *testing.T) {
	for _, src := range []string{
		"x: int & >=1 & <=10 | *11",
		"x: *1 | 2",
		"x: string & =~\"^hello\"",
		"x: [...string]",
		"x: {[string]: string}",
		"x: int, X: string",
		"validate: bool",
		"configPluginID: string",
		"x: int | string",
	} {
		t.Run(src, func(t *testing.T) {
			v := cuecontext.New().CompileString(src)
			require.NoError(t, v.Err())
			_, err := generatePluginConfig(v)
			require.Error(t, err)
		})
	}
}

func TestPluginConfigDuration(t *testing.T) {
	ctx := cuecontext.New()
	v := ctx.CompileString(`import t "time"
#Interval: t.Duration
watcher: interval: #Interval | *"5m"
timeout: t.Duration
delay?: t.Duration
label: string | *"5m"
`)
	require.NoError(t, v.Err())
	g, err := generatePluginConfig(v)
	require.NoError(t, err)
	require.True(t, g.usesTime)
	require.Empty(t, g.checks.String())
	for _, field := range []string{
		"Interval time.Duration `default:\"5m\"`",
		"Timeout time.Duration `required:\"true\"`",
		"Delay *time.Duration",
		"Label string `default:\"5m\"`",
	} {
		require.Contains(t, g.fields.String(), field)
	}
}

func TestPluginConfigInvalidDuration(t *testing.T) {
	for _, src := range []string{
		`time.Duration | *"5min"`,
		`time.Duration | *"500"`,
		`time.Duration & !="0s"`,
		`time.Time | *"5m"`,
	} {
		v := cuecontext.New().CompileString("import \"time\"\ninterval: " + src)
		require.NoError(t, v.Err())
		_, err := generatePluginConfig(v)
		require.Error(t, err)
	}
}

func TestPluginConfigLegacyEnv(t *testing.T) {
	ctx := cuecontext.New()
	v := ctx.CompileString(`
 gateway: url: string @legacyEnvVar("AI_GATEWAY_URL", "OLD_GATEWAY_URL")
 gateway: model: *"small" | string @legacyEnvVar("JOKE_MODEL")
 retry?: int @legacyEnvVar("RETRY")
 `)
	require.NoError(t, v.Err())
	g, err := generatePluginConfig(v)
	require.NoError(t, err)
	var out bytes.Buffer
	g.writeTo(&out)
	for _, want := range []string{
		"Url string `required:\"true\" legacyEnvVar:\"AI_GATEWAY_URL,OLD_GATEWAY_URL\"`",
		"Model string `default:\"small\" legacyEnvVar:\"JOKE_MODEL\"`",
		"Retry *int `legacyEnvVar:\"RETRY\"`",
	} {
		require.Contains(t, out.String(), want)
	}

	for _, src := range []string{`url: string @legacyEnvVar()`, `url: string @legacyEnvVar("not-a-name")`} {
		_, err := generatePluginConfig(ctx.CompileString(src))
		require.ErrorContains(t, err, "@legacyEnvVar", src)
	}
}
