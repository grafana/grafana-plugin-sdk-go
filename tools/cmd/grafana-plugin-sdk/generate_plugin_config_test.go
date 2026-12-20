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
