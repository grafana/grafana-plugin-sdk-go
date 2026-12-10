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
)

// The SDK types register their codecs as streaming methods, which encoding/json and
// encoding/json/v2 call in preference to MarshalJSON and UnmarshalJSON.
func TestTypesImplementStreamingJSON(t *testing.T) {
	for _, v := range []any{&data.Frame{}, new(data.Frames), data.Labels{}, &backend.QueryDataResponse{}, backend.QueryDataResponse{}, backend.DataResponse{}} {
		require.Implements(t, (*jsonv2.MarshalerTo)(nil), v)
	}
	for _, v := range []any{&data.Frame{}, new(data.Frames), &data.Threshold{}, &backend.QueryDataResponse{}} {
		require.Implements(t, (*jsonv2.UnmarshalerFrom)(nil), v)
	}
	// The experimental query types keep MarshalJSON and UnmarshalJSON only.
	for _, v := range []any{&query.DataQuery{}, &query.DataSourceRef{}} {
		require.NotImplements(t, (*jsonv2.MarshalerTo)(nil), v)
		require.NotImplements(t, (*jsonv2.UnmarshalerFrom)(nil), v)
	}
}

// A type that embeds an SDK type and overrides its JSON methods keeps its override with every
// JSON API, as long as it overrides the streaming methods too.
func TestEmbeddedJSONOverrides(t *testing.T) {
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
		{"v2_v1_options", func(v any) ([]byte, error) { return jsonv2.Marshal(v, json.DefaultOptionsV1()) }, func(b []byte, v any) error { return jsonv2.Unmarshal(b, v, json.DefaultOptionsV1()) }},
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

func (s *overrideState) setError(err error)   { s.err = err }
func (s *overrideState) decodedBytes() []byte { return s.input }
func (s overrideState) marshal() ([]byte, error) {
	return []byte(`{"custom":true}`), s.err
}
func (s overrideState) marshalTo(enc *jsontext.Encoder) error {
	if s.err != nil {
		return s.err
	}
	return enc.WriteValue(jsontext.Value(`{"custom":true}`))
}
func (s *overrideState) unmarshal(b []byte) error { s.input = bytes.Clone(b); return s.err }
func (s *overrideState) unmarshalFrom(dec *jsontext.Decoder) error {
	b, err := dec.ReadValue()
	if err != nil {
		return err
	}
	return s.unmarshal(b)
}

type frameOverride struct {
	*data.Frame
	overrideState
}

func (v frameOverride) MarshalJSON() ([]byte, error)                   { return v.marshal() }
func (v frameOverride) MarshalJSONTo(enc *jsontext.Encoder) error      { return v.marshalTo(enc) }
func (v *frameOverride) UnmarshalJSON(b []byte) error                  { return v.unmarshal(b) }
func (v *frameOverride) UnmarshalJSONFrom(dec *jsontext.Decoder) error { return v.unmarshalFrom(dec) }

type framesOverride struct {
	data.Frames
	overrideState
}

func (v framesOverride) MarshalJSON() ([]byte, error)                   { return v.marshal() }
func (v framesOverride) MarshalJSONTo(enc *jsontext.Encoder) error      { return v.marshalTo(enc) }
func (v *framesOverride) UnmarshalJSON(b []byte) error                  { return v.unmarshal(b) }
func (v *framesOverride) UnmarshalJSONFrom(dec *jsontext.Decoder) error { return v.unmarshalFrom(dec) }

type labelsOverride struct {
	data.Labels
	overrideState
}

func (v labelsOverride) MarshalJSON() ([]byte, error)              { return v.marshal() }
func (v labelsOverride) MarshalJSONTo(enc *jsontext.Encoder) error { return v.marshalTo(enc) }

type thresholdOverride struct {
	data.Threshold
	overrideState
}

func (v *thresholdOverride) UnmarshalJSON(b []byte) error { return v.unmarshal(b) }
func (v *thresholdOverride) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	return v.unmarshalFrom(dec)
}

type queryResponseOverride struct {
	backend.QueryDataResponse
	overrideState
}

func (v queryResponseOverride) MarshalJSON() ([]byte, error)              { return v.marshal() }
func (v queryResponseOverride) MarshalJSONTo(enc *jsontext.Encoder) error { return v.marshalTo(enc) }
func (v *queryResponseOverride) UnmarshalJSON(b []byte) error             { return v.unmarshal(b) }
func (v *queryResponseOverride) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	return v.unmarshalFrom(dec)
}

type dataResponseOverride struct {
	backend.DataResponse
	overrideState
}

func (v dataResponseOverride) MarshalJSON() ([]byte, error)              { return v.marshal() }
func (v dataResponseOverride) MarshalJSONTo(enc *jsontext.Encoder) error { return v.marshalTo(enc) }

// The query types have no streaming methods, so overriding MarshalJSON and UnmarshalJSON is enough.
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

func (v queryResponsePointerOverride) MarshalJSON() ([]byte, error) { return v.marshal() }
func (v queryResponsePointerOverride) MarshalJSONTo(enc *jsontext.Encoder) error {
	return v.marshalTo(enc)
}
func (v *queryResponsePointerOverride) UnmarshalJSON(b []byte) error { return v.unmarshal(b) }
func (v *queryResponsePointerOverride) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	return v.unmarshalFrom(dec)
}

type nestedFrameOverride struct {
	*frameOverride
	overrideState
}

func (v nestedFrameOverride) MarshalJSON() ([]byte, error)              { return v.marshal() }
func (v nestedFrameOverride) MarshalJSONTo(enc *jsontext.Encoder) error { return v.marshalTo(enc) }
func (v *nestedFrameOverride) UnmarshalJSON(b []byte) error             { return v.unmarshal(b) }
func (v *nestedFrameOverride) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	return v.unmarshalFrom(dec)
}

// encoding/json/v2 with encoding/json's options writes what encoding/json writes.
func TestJSONV2WithV1OptionsNativeValues(t *testing.T) {
	for _, value := range []any{
		data.Labels(nil), data.Labels{"a": "<test>"},
		data.ValueMappings(nil), data.Frames(nil), new(data.Frames),
		backend.QueryDataResponse{}, backend.DataResponse{}, query.NewDataQuery(map[string]any{"expr": "<test>"}),
	} {
		want, err := json.Marshal(value)
		require.NoError(t, err)
		got, err := jsonv2.Marshal(value, json.DefaultOptionsV1())
		require.NoError(t, err)
		require.Equal(t, string(want), string(got), "%T", value)
	}
}
