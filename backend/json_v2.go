package backend

// The encoding/json/v2 codecs, used when GF_PLUGIN_JSON_V2 is set (see internal/sdkjson).
// json_iter.go has the json-iterator codecs; both write the same JSON values.

import (
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/grafana/grafana-plugin-sdk-go/v3/data"
	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/sdkjson"
)

//-----------------------------------------------------------------
// Writers
//-----------------------------------------------------------------

func writeDataResponseJSON(dr *DataResponse, enc *jsontext.Encoder) error {
	w := sdkjson.NewWriter(enc)
	w.BeginObject()

	status := dr.Status
	if dr.Error != nil {
		w.Name("error")
		w.String(dr.Error.Error())

		if !status.IsValid() {
			status = statusFromError(dr.Error)
		}

		w.Name("errorSource")
		w.String(string(dr.ErrorSource))
	}

	if status.IsValid() {
		w.Name("status")
		w.Int(int64(status))
	} else if status == 0 {
		w.Name("status")
		w.Int(int64(StatusOK))
	}

	if dr.Frames != nil {
		w.Name("frames")
		w.BeginArray()
		for _, frame := range dr.Frames {
			if frame == nil {
				w.Null()
				continue
			}
			w.Do(func(enc *jsontext.Encoder) error { return jsonv2.MarshalEncode(enc, frame) })
		}
		w.EndArray()
	}

	w.EndObject()
	return w.Err()
}

func writeQueryDataResponseJSON(qdr *QueryDataResponse, enc *jsontext.Encoder) error {
	w := sdkjson.NewWriter(enc)
	w.BeginObject()
	w.Name("results")
	w.BeginObject()
	// Sorted, so the same response always produces the same JSON
	for _, refID := range slices.Sorted(maps.Keys(qdr.Responses)) {
		res := qdr.Responses[refID]
		w.Name(refID)
		w.Do(func(enc *jsontext.Encoder) error { return writeDataResponseJSON(&res, enc) })
	}
	w.EndObject()
	w.EndObject()
	return w.Err()
}

//-----------------------------------------------------------------
// Readers
//-----------------------------------------------------------------

func readQueryDataResultsJSON(qdr *QueryDataResponse, dec *jsontext.Decoder) error {
	found := false
	return sdkjson.ReadObject(dec, func(name string) error {
		switch name {
		case "results":
			if found {
				return errors.New("read results: already found results")
			}
			found = true

			qdr.Responses = make(Responses)
			// An empty refId is not allowed, but it may happen and is kept.
			return sdkjson.ReadObject(dec, func(refID string) error {
				dr := DataResponse{}
				if err := readDataResponseJSON(&dr, dec); err != nil {
					return err
				}
				qdr.Responses[refID] = dr
				return nil
			})

		default:
			return fmt.Errorf("bind l1: unexpected field: %s", name)
		}
	})
}

func readDataResponseJSON(rsp *DataResponse, dec *jsontext.Decoder) error {
	return sdkjson.ReadObject(dec, func(name string) error {
		switch name {
		case "error":
			msg, err := readString(dec)
			rsp.Error = errors.New(msg)
			return err

		case "status":
			tok, err := dec.ReadToken()
			if err != nil {
				return err
			}
			if tok.Kind() != '0' {
				return fmt.Errorf("status: expected a number, found %v", tok.Kind())
			}
			status, err := tok.Int()
			rsp.Status = Status(status)
			return err

		case "errorSource":
			src, err := readString(dec)
			rsp.ErrorSource = ErrorSource(src)
			return err

		case "frames":
			return sdkjson.ReadArray(dec, func() error {
				frame := &data.Frame{}
				if err := jsonv2.UnmarshalDecode(dec, frame); err != nil {
					return err
				}
				rsp.Frames = append(rsp.Frames, frame)
				return nil
			})

		default:
			return fmt.Errorf("bind l2: unexpected field: %s", name)
		}
	})
}

// readString reads a string; null reads as "".
func readString(dec *jsontext.Decoder) (string, error) {
	tok, err := dec.ReadToken()
	if err != nil {
		return "", err
	}
	switch tok.Kind() {
	case '"':
		return tok.String(), nil
	case 'n':
		return "", nil
	}
	return "", fmt.Errorf("expected a string, found %v", tok.Kind())
}
