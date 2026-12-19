package manifestutil

import (
	jsonv1 "encoding/json"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"strings"

	"k8s.io/kube-openapi/pkg/spec3"
)

// PreserveOperationExtensions restores extension values without losing JSON number precision.
func PreserveOperationExtensions(paths map[string]spec3.PathProps, source map[string]any) {
	for path, props := range paths {
		rawPath, _ := source[path].(map[string]any)
		for method, operation := range map[string]*spec3.Operation{
			"get": props.Get, "put": props.Put, "post": props.Post, "delete": props.Delete,
			"options": props.Options, "head": props.Head, "patch": props.Patch, "trace": props.Trace,
		} {
			if operation == nil {
				continue
			}
			rawOperation, _ := rawPath[method].(map[string]any)
			for name, value := range rawOperation {
				if strings.HasPrefix(name, "x-") {
					if operation.Extensions == nil {
						operation.Extensions = make(map[string]any)
					}
					operation.Extensions[name] = value
				}
			}
		}
	}
}

// JSONNumbers preserves arbitrary JSON numbers while decoding versioned manifests.
var JSONNumbers = json.WithUnmarshalers(json.UnmarshalFromFunc(func(dec *jsontext.Decoder, value *any) error {
	if dec.PeekKind() != '0' {
		return errors.ErrUnsupported
	}
	number, err := dec.ReadValue()
	if err == nil {
		*value = jsonv1.Number(number)
	}
	return err
}))
