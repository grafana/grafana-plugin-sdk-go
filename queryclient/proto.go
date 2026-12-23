package queryclient

import (
	"encoding/json/v2"
	"errors"
	"fmt"

	"google.golang.org/protobuf/encoding/protowire"

	"github.com/grafana/grafana-plugin-sdk-go/v3/backend"
	"github.com/grafana/grafana-plugin-sdk-go/v3/data"
	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/arrowcodec"
)

// protobufResponse is the media type of a response encoded as the protobuf QueryDataResponse of
// the v0 plugin protocol (grafana-plugin-sdk-go/proto/backend.proto, package pluginv2), with Arrow
// frames. Query asks for it only when the program imports data/arrow.
const protobufResponse = "application/vnd.grafana.pluginv2.QueryDataResponse"

// The field numbers of pluginv2.QueryDataResponse, its map entries, and pluginv2.DataResponse.
const (
	responsesField = 1 // QueryDataResponse.responses: map<string, DataResponse>

	entryKey   = 1
	entryValue = 2

	framesField      = 1 // repeated bytes
	errorField       = 2 // string
	statusField      = 4 // int32
	errorSourceField = 5 // string
	formatField      = 6 // DataFrameFormat: ARROW = 0, JSON = 1
)

// readProtobuf decodes a protobuf response into the response Grafana sends as JSON.
func readProtobuf(b []byte) (*backend.QueryDataResponse, error) {
	rsp := &backend.QueryDataResponse{Responses: backend.Responses{}}
	err := eachField(b, func(num protowire.Number, typ protowire.Type, v []byte) error {
		if num != responsesField || typ != protowire.BytesType {
			return nil
		}
		var refID string
		var value []byte
		if err := eachField(v, func(num protowire.Number, typ protowire.Type, v []byte) error {
			switch {
			case num == entryKey && typ == protowire.BytesType:
				refID = string(v)
			case num == entryValue && typ == protowire.BytesType:
				value = v
			}
			return nil
		}); err != nil {
			return err
		}
		dr, err := readDataResponse(value)
		if err != nil {
			return fmt.Errorf("query %q: %w", refID, err)
		}
		rsp.Responses[refID] = dr
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("query: read the protobuf response: %w", err)
	}
	return rsp, nil
}

func readDataResponse(b []byte) (backend.DataResponse, error) {
	var (
		frames              [][]byte
		errMsg, errorSource string
		status, format      uint64
	)
	err := eachField(b, func(num protowire.Number, typ protowire.Type, v []byte) error {
		switch {
		case num == framesField && typ == protowire.BytesType:
			frames = append(frames, v)
		case num == errorField && typ == protowire.BytesType:
			errMsg = string(v)
		case num == errorSourceField && typ == protowire.BytesType:
			errorSource = string(v)
		case num == statusField && typ == protowire.VarintType:
			status, _ = protowire.ConsumeVarint(v)
		case num == formatField && typ == protowire.VarintType:
			format, _ = protowire.ConsumeVarint(v)
		}
		return nil
	})
	if err != nil {
		return backend.DataResponse{}, err
	}

	dr := backend.DataResponse{Status: backend.Status(int32(status))}
	if len(frames) > 0 {
		dr.Frames = make(data.Frames, len(frames))
	}
	if !dr.Status.IsValid() {
		dr.Status = backend.StatusUnknown
	}
	for i, b := range frames {
		var frame *data.Frame
		switch format {
		case 0: // ARROW
			if arrowcodec.Arrow == nil {
				return backend.DataResponse{}, arrowcodec.ErrNotLinked
			}
			frame, err = arrowcodec.Arrow.UnmarshalFrame(b)
		case 1: // JSON
			frame = &data.Frame{}
			err = json.Unmarshal(b, frame)
		default:
			err = fmt.Errorf("unknown frame format %d", format)
		}
		if err != nil {
			return backend.DataResponse{}, fmt.Errorf("frame %d: %w", i, err)
		}
		dr.Frames[i] = frame
	}
	if errMsg != "" {
		dr.Error = errors.New(errMsg)
		dr.ErrorSource = backend.ErrorSource(errorSource)
	}
	return dr, nil
}

// eachField calls fn with each field of a protobuf message: the value of a bytes field, or the
// encoded value of another field.
func eachField(b []byte, fn func(num protowire.Number, typ protowire.Type, v []byte) error) error {
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			return protowire.ParseError(n)
		}
		b = b[n:]
		var v []byte
		if typ == protowire.BytesType {
			v, n = protowire.ConsumeBytes(b)
		} else {
			n = protowire.ConsumeFieldValue(num, typ, b)
			if n >= 0 {
				v = b[:n]
			}
		}
		if n < 0 {
			return protowire.ParseError(n)
		}
		b = b[n:]
		if err := fn(num, typ, v); err != nil {
			return err
		}
	}
	return nil
}
