package resource

import (
	jsonv1 "encoding/json"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"io"

	"k8s.io/apimachinery/pkg/runtime"
)

// ReadJSON decodes the Kubernetes-style JSON object in `in` into `into`.
func ReadJSON(in io.Reader, into runtime.Object) error {
	return json.UnmarshalDecode(jsontext.NewDecoder(in), into, jsonv1.DefaultOptionsV1())
}

// WriteJSON encodes obj as a Kubernetes-style JSON object, as it is sent to the API server.
// Unlike json.Marshal, it writes secure create values as plaintext. It does not consume them.
func WriteJSON(out io.Writer, obj runtime.Object) error {
	return json.MarshalWrite(out, obj, jsonv1.DefaultOptionsV1(), plaintextSecureValues)
}

// plaintextSecureValues overrides RawSecureValue's redacting MarshalJSON. Objects with their own
// marshalers implement MarshalJSONTo and encode with the encoder's options, so it reaches them too.
var plaintextSecureValues = json.WithMarshalers(json.MarshalToFunc(
	func(enc *jsontext.Encoder, v RawSecureValue) error {
		return enc.WriteToken(jsontext.String(string(v)))
	}))
