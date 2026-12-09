package v0alpha1

import (
	"encoding/json/jsontext"
	json "encoding/json/v2"

	"github.com/grafana/grafana-plugin-sdk-go/v3/backend"
	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/sdkjson"
)

var jsonV2Options = sdkjson.WithCodecs(backend.ExperimentalJSONV2Options(),
	json.MarshalToFunc(func(enc *jsontext.Encoder, q *DataQuery) error { return q.marshalJSONTo(enc) }),
	json.JoinUnmarshalers(
		json.UnmarshalFromFunc(func(dec *jsontext.Decoder, q *DataQuery) error { return q.unmarshalJSONFrom(dec) }),
		json.UnmarshalFromFunc(func(dec *jsontext.Decoder, r *DataSourceRef) error { return r.unmarshalJSONFrom(dec) }),
	),
)
