package data

import (
	jsonv1 "encoding/json"
	"encoding/json/jsontext"
	json "encoding/json/v2"

	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/sdkjson"
)

// ExperimentalJSONV2Options selects the streaming v2 codecs for frames and their metadata.
// Pass it to encoding/json/v2 functions such as MarshalWrite and UnmarshalRead.
// It preserves the SDK's v1 JSON conventions and is independent of GF_PLUGIN_JSON_V2.
// The options can be reused by concurrent calls.
//
// EXPERIMENTAL: This is a temporary production evaluation hook, not a supported
// API contract. It may change or be removed without a compatibility guarantee.
// Existing callers should keep using the default JSON APIs.
func ExperimentalJSONV2Options() json.Options { return jsonV2Options }

// Legacy error reporting validates the entire input before decoding, which would
// buffer streaming responses. Keep the wire conventions but use v2 error handling.
var jsonV2Options = sdkjson.WithCodecs(json.JoinOptions(sdkjson.V1, jsonv1.ReportErrorsWithLegacySemantics(false)),
	json.JoinMarshalers(
		json.MarshalToFunc(func(enc *jsontext.Encoder, f *Frame) error { return f.marshalJSONTo(enc) }),
		json.MarshalToFunc(func(enc *jsontext.Encoder, f *Frames) error { return f.marshalJSONTo(enc) }),
		json.MarshalToFunc(func(enc *jsontext.Encoder, l Labels) error { return l.marshalJSONTo(enc) }),
		json.MarshalFunc(ValueMappings.marshalJSONV2),
	),
	json.JoinUnmarshalers(
		json.UnmarshalFromFunc(func(dec *jsontext.Decoder, f *Frame) error { return f.unmarshalJSONFrom(dec) }),
		json.UnmarshalFromFunc(func(dec *jsontext.Decoder, f *Frames) error { return f.unmarshalJSONFrom(dec) }),
		json.UnmarshalFromFunc(func(dec *jsontext.Decoder, t *Threshold) error { return t.unmarshalJSONFrom(dec) }),
		json.UnmarshalFunc(func(b []byte, m *ValueMappings) error { return m.unmarshalJSONV2(b) }),
	),
)
