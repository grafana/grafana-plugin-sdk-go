package backend

import (
	"encoding/json/jsontext"
	json "encoding/json/v2"

	"github.com/grafana/grafana-plugin-sdk-go/v3/data"
	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/sdkjson"
)

// ExperimentalJSONV2Options selects the streaming v2 codecs for query responses, frames and metadata.
// Pass it to encoding/json/v2 functions such as MarshalWrite and UnmarshalRead.
// It preserves the SDK's v1 JSON conventions and is independent of GF_PLUGIN_JSON_V2.
// The options can be reused by concurrent calls.
//
// EXPERIMENTAL: This is a temporary production evaluation hook, not a supported
// API contract. It may change or be removed without a compatibility guarantee.
// Existing callers should keep using the default JSON APIs.
func ExperimentalJSONV2Options() json.Options { return jsonV2Options }

var jsonV2Options = sdkjson.WithCodecs(data.ExperimentalJSONV2Options(),
	json.JoinMarshalers(
		json.MarshalToFunc(func(enc *jsontext.Encoder, r *QueryDataResponse) error { return r.marshalJSONTo(enc) }),
		json.MarshalToFunc(func(enc *jsontext.Encoder, r *DataResponse) error { return r.marshalJSONTo(enc) }),
	),
	json.UnmarshalFromFunc(func(dec *jsontext.Decoder, r *QueryDataResponse) error { return r.unmarshalJSONFrom(dec) }),
)
