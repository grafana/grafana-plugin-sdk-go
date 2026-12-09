package sdkjson_test

import (
	"bytes"
	"encoding/json"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/grafana/grafana-plugin-sdk-go/v3/backend"
	"github.com/grafana/grafana-plugin-sdk-go/v3/data"
	query "github.com/grafana/grafana-plugin-sdk-go/v3/experimental/apis/datasource/v0alpha1"
	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/sdkjson"
)

// Streaming codecs must not add methods that shadow legacy overrides on embedding types.
func TestDisabledV2PreservesEmbeddedJSONOverrides(t *testing.T) {
	t.Cleanup(sdkjson.SetV2(false))
	cases := []struct {
		name     string
		newValue func() overrideProbe
	}{
		{"Frame", func() overrideProbe { return &frameOverride{Frame: &data.Frame{}} }},
		{"NilFrame", func() overrideProbe { return &frameOverride{} }},
		{"NilQueryDataResponse", func() overrideProbe { return &queryResponsePointerOverride{} }},
		{"NilIntermediateEmbedding", func() overrideProbe { return &nestedFrameOverride{} }},
		{"Frames", func() overrideProbe { return &framesOverride{} }},
		{"Labels", func() overrideProbe { return &labelsOverride{} }},
		{"Threshold", func() overrideProbe { return &thresholdOverride{} }},
		{"QueryDataResponse", func() overrideProbe { return &queryResponseOverride{} }},
		{"DataResponse", func() overrideProbe { return &dataResponseOverride{} }},
		{"DataQuery", func() overrideProbe { return &queryOverride{} }},
		{"DataSourceRef", func() overrideProbe { return &sourceOverride{} }},
	}
	apis := []struct {
		name      string
		marshal   func(any) ([]byte, error)
		unmarshal func([]byte, any) error
	}{
		{"v1", json.Marshal, json.Unmarshal},
		{"v2_explicit", func(v any) ([]byte, error) { return jsonv2.Marshal(v, backend.ExperimentalJSONV2Options()) }, func(b []byte, v any) error { return jsonv2.Unmarshal(b, v, backend.ExperimentalJSONV2Options()) }},
		{"v2", func(v any) ([]byte, error) { return jsonv2.Marshal(v) }, func(b []byte, v any) error { return jsonv2.Unmarshal(b, v) }},
		{"v2_stream", func(v any) ([]byte, error) {
			var b bytes.Buffer
			err := jsonv2.MarshalEncode(jsontext.NewEncoder(&b), v)
			return bytes.TrimSpace(b.Bytes()), err
		}, func(b []byte, v any) error { return jsonv2.UnmarshalDecode(jsontext.NewDecoder(bytes.NewReader(b)), v) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for _, api := range apis {
				t.Run(api.name, func(t *testing.T) {
					v := tc.newValue()
					if _, ok := v.(json.Marshaler); ok {
						b, err := api.marshal(v)
						require.NoError(t, err)
						require.Equal(t, `{"custom":true}`, string(b))
						cause := errors.New("custom marshal failed")
						v.setError(cause)
						_, err = api.marshal(v)
						require.ErrorIs(t, err, cause)
					}
					v = tc.newValue()
					if _, ok := v.(json.Unmarshaler); ok {
						input := []byte(`{"custom":true}`)
						require.NoError(t, api.unmarshal(input, v))
						require.Equal(t, input, v.decodedBytes())
						cause := errors.New("custom unmarshal failed")
						v.setError(cause)
						require.ErrorIs(t, api.unmarshal(input, v), cause)
					}
				})
			}
		})
	}
}

type overrideProbe interface {
	setError(error)
	decodedBytes() []byte
}

type overrideState struct {
	input []byte
	err   error
}

func (s *overrideState) setError(err error)       { s.err = err }
func (s *overrideState) decodedBytes() []byte     { return s.input }
func (s overrideState) marshal() ([]byte, error)  { return []byte(`{"custom":true}`), s.err }
func (s *overrideState) unmarshal(b []byte) error { s.input = bytes.Clone(b); return s.err }

type frameOverride struct {
	*data.Frame
	overrideState
}

func (v frameOverride) MarshalJSON() ([]byte, error)  { return v.marshal() }
func (v *frameOverride) UnmarshalJSON(b []byte) error { return v.unmarshal(b) }

type framesOverride struct {
	data.Frames
	overrideState
}

func (v framesOverride) MarshalJSON() ([]byte, error)  { return v.marshal() }
func (v *framesOverride) UnmarshalJSON(b []byte) error { return v.unmarshal(b) }

type labelsOverride struct {
	data.Labels
	overrideState
}

func (v labelsOverride) MarshalJSON() ([]byte, error) { return v.marshal() }

type thresholdOverride struct {
	data.Threshold
	overrideState
}

func (v *thresholdOverride) UnmarshalJSON(b []byte) error { return v.unmarshal(b) }

type queryResponseOverride struct {
	backend.QueryDataResponse
	overrideState
}

func (v queryResponseOverride) MarshalJSON() ([]byte, error)  { return v.marshal() }
func (v *queryResponseOverride) UnmarshalJSON(b []byte) error { return v.unmarshal(b) }

type dataResponseOverride struct {
	backend.DataResponse
	overrideState
}

func (v dataResponseOverride) MarshalJSON() ([]byte, error) { return v.marshal() }

type queryOverride struct {
	query.DataQuery
	overrideState
}

func (v queryOverride) MarshalJSON() ([]byte, error)  { return v.marshal() }
func (v *queryOverride) UnmarshalJSON(b []byte) error { return v.unmarshal(b) }

type sourceOverride struct {
	query.DataSourceRef
	overrideState
}

func (v *sourceOverride) UnmarshalJSON(b []byte) error { return v.unmarshal(b) }

type queryResponsePointerOverride struct {
	*backend.QueryDataResponse
	overrideState
}

func (v queryResponsePointerOverride) MarshalJSON() ([]byte, error)  { return v.marshal() }
func (v *queryResponsePointerOverride) UnmarshalJSON(b []byte) error { return v.unmarshal(b) }

type nestedFrameOverride struct {
	*frameOverride
	overrideState
}

func (v nestedFrameOverride) MarshalJSON() ([]byte, error)  { return v.marshal() }
func (v *nestedFrameOverride) UnmarshalJSON(b []byte) error { return v.unmarshal(b) }

func TestExistingTypesDoNotImplementStreamingJSONInterfaces(t *testing.T) {
	for _, v := range []any{&data.Frame{}, new(data.Frames), data.Labels{}, &data.Threshold{}, &backend.QueryDataResponse{}, &backend.DataResponse{}, &query.DataQuery{}, &query.DataSourceRef{}} {
		require.NotImplements(t, (*jsonv2.MarshalerTo)(nil), v)
		require.NotImplements(t, (*jsonv2.UnmarshalerFrom)(nil), v)
	}
}

func TestExperimentalJSONV2OptionsNativeValues(t *testing.T) {
	t.Cleanup(sdkjson.SetV2(true))
	for _, value := range []any{
		data.Labels(nil), data.Labels{"a": "<test>"},
		data.ValueMappings(nil), data.Frames(nil), new(data.Frames),
		backend.QueryDataResponse{}, backend.DataResponse{}, query.NewDataQuery(map[string]any{"expr": "<test>"}),
	} {
		want, err := json.Marshal(value)
		require.NoError(t, err)
		got, err := jsonv2.Marshal(value, backend.ExperimentalJSONV2Options())
		require.NoError(t, err)
		require.Equal(t, string(want), string(got), "%T", value)
	}
}
