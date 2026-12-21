package app

import (
	"encoding/json/v2"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestKindHooks(t *testing.T) {
	script := HookHandler{Engine: "risor", Script: "true"}
	callback := HookHandler{Engine: "plugin"}
	local := AdmissionHook{Operations: []AdmissionOperation{"CREATE"}, Default: &script}
	plugin := AdmissionHook{Operations: []AdmissionOperation{"UPDATE"}, Default: &callback}
	override := local
	override.Versions = map[string]HookHandler{"v1": callback}

	for _, tc := range []struct {
		name              string
		hooks             KindHooks
		zero, declarative bool
	}{
		{"empty", KindHooks{}, true, true},
		{"empty slices", KindHooks{Validation: []AdmissionHook{}, Conversions: []ObjectConversion{}}, true, true},
		{"mutation", KindHooks{Mutation: &local}, false, true},
		{"validation", KindHooks{Validation: []AdmissionHook{local}}, false, true},
		{"conversion", KindHooks{Conversions: []ObjectConversion{{Engine: "noop"}}}, false, true},
		{"plugin mutation", KindHooks{Mutation: &plugin}, false, false},
		{"version override", KindHooks{Mutation: &override}, false, false},
		{"mixed validation", KindHooks{Validation: []AdmissionHook{local, plugin}}, false, false},
		{"validation override", KindHooks{Validation: []AdmissionHook{override}}, false, false},
		{"plugin conversion", KindHooks{Mutation: &local, Conversions: []ObjectConversion{{Engine: "risor"}, {Engine: "plugin"}}}, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.zero, tc.hooks.IsZero())
			require.Equal(t, tc.declarative, tc.hooks.Declarative())
			data, err := json.Marshal(KindDefinition{Hooks: tc.hooks})
			require.NoError(t, err)
			var fields map[string]any
			require.NoError(t, json.Unmarshal(data, &fields))
			_, present := fields["hooks"]
			require.Equal(t, !tc.zero, present)
		})
	}
}
