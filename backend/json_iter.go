package backend

// The json-iterator codecs, used unless GF_PLUGIN_JSON_V2 is set (see internal/sdkjson).
// json_v2.go has the encoding/json/v2 codecs; both write the same JSON values.

import (
	"errors"
	"sort"
	"unsafe"

	"github.com/grafana/grafana-plugin-sdk-go/v3/data"
	jsoniter "github.com/json-iterator/go"

	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/sdkjson"
)

func init() { //nolint:gochecknoinits
	jsoniter.RegisterTypeEncoder("backend.DataResponse", &dataResponseCodec{})
	jsoniter.RegisterTypeEncoder("backend.QueryDataResponse", &queryDataResponseCodec{})
	jsoniter.RegisterTypeDecoder("backend.QueryDataResponse", &queryDataResponseCodec{})
}

type dataResponseCodec struct{}

func (codec *dataResponseCodec) IsEmpty(ptr unsafe.Pointer) bool {
	dr := (*DataResponse)(ptr)
	return dr.Error == nil && dr.Frames == nil
}

func (codec *dataResponseCodec) Encode(ptr unsafe.Pointer, stream *jsoniter.Stream) {
	dr := (*DataResponse)(ptr)
	if sdkjson.V2() {
		sdkjson.IterWriteV2(stream, dr.marshalJSONTo, jsonV2Options)
		return
	}
	iterWriteDataResponseJSON(dr, stream)
}

type queryDataResponseCodec struct{}

func (codec *queryDataResponseCodec) IsEmpty(ptr unsafe.Pointer) bool {
	qdr := *((*QueryDataResponse)(ptr))
	return qdr.Responses == nil
}

func (codec *queryDataResponseCodec) Encode(ptr unsafe.Pointer, stream *jsoniter.Stream) {
	qdr := (*QueryDataResponse)(ptr)
	if sdkjson.V2() {
		sdkjson.IterWriteV2(stream, qdr.marshalJSONTo, jsonV2Options)
		return
	}
	iterWriteQueryDataResponseJSON(qdr, stream)
}

func (codec *queryDataResponseCodec) Decode(ptr unsafe.Pointer, iter *jsoniter.Iterator) {
	if sdkjson.V2() {
		sdkjson.IterReadV2(iter, (*QueryDataResponse)(ptr).unmarshalJSONFrom, jsonV2Options)
		return
	}
	iterReadQueryDataResultsJSON((*QueryDataResponse)(ptr), iter)
}

//-----------------------------------------------------------------
// Private stream readers
//-----------------------------------------------------------------

func iterWriteDataResponseJSON(dr *DataResponse, stream *jsoniter.Stream) {
	stream.WriteObjectStart()
	started := false

	status := dr.Status

	if dr.Error != nil {
		stream.WriteObjectField("error")
		stream.WriteString(dr.Error.Error())
		started = true

		if !status.IsValid() {
			status = statusFromError(dr.Error)
		}

		stream.WriteMore()
		stream.WriteObjectField("errorSource")
		stream.WriteString(string(dr.ErrorSource))
	}

	if status.IsValid() || status == 0 {
		if started {
			stream.WriteMore()
		}
		stream.WriteObjectField("status")
		if status.IsValid() {
			stream.WriteInt32(int32(status)) // #nosec G115 -- Status values are HTTP status codes (100-599), always fit in int32
		} else if status == 0 {
			stream.WriteInt32(int32(StatusOK))
		}
		started = true
	}

	if dr.Frames != nil {
		if started {
			stream.WriteMore()
		}

		started = false
		stream.WriteObjectField("frames")
		stream.WriteArrayStart()
		for _, frame := range dr.Frames {
			if started {
				stream.WriteMore()
			}
			stream.WriteVal(frame)
			started = true
		}
		stream.WriteArrayEnd()
	}

	stream.WriteObjectEnd()
}

func iterWriteQueryDataResponseJSON(qdr *QueryDataResponse, stream *jsoniter.Stream) {
	stream.WriteObjectStart()
	stream.WriteObjectField("results")
	stream.WriteObjectStart()
	started := false

	refIDs := []string{}
	for refID := range qdr.Responses {
		refIDs = append(refIDs, refID)
	}
	sort.Strings(refIDs)

	// Make sure all keys in the result are written
	for _, refID := range refIDs {
		res := qdr.Responses[refID]

		if started {
			stream.WriteMore()
		}
		stream.WriteObjectField(refID)
		obj := res // avoid implicit memory
		iterWriteDataResponseJSON(&obj, stream)
		started = true
	}
	stream.WriteObjectEnd()

	stream.WriteObjectEnd()
}

//-----------------------------------------------------------------
// Private stream readers
//-----------------------------------------------------------------

func iterReadQueryDataResultsJSON(qdr *QueryDataResponse, iter *jsoniter.Iterator) {
	found := false

	for l1Field := iter.ReadObject(); l1Field != ""; l1Field = iter.ReadObject() {
		switch l1Field {
		case "results":
			if found {
				iter.ReportError("read results", "already found results")
				return
			}
			found = true

			qdr.Responses = make(Responses)

			l2Field := iter.ReadObject()
			// the response may have an empty-string refId. this is not allowed,
			// but it may happen, and we want to be able to handle the case.
			// jsonIter uses empty-string to signalize both of these cases:
			// - end of object
			// - key found with the value empty-string
			// to be able to differentiate between these two cases, we use the `WhatIsNext()`
			// function, that tells us what is coming next, but does not consume content.
			for l2Field != "" || iter.WhatIsNext() == jsoniter.ObjectValue {
				dr := DataResponse{}
				iterReadDataResponseJSON(&dr, iter)
				qdr.Responses[l2Field] = dr

				l2Field = iter.ReadObject()
			}

		default:
			iter.ReportError("bind l1", "unexpected field: "+l1Field)
			return
		}
	}
}

func iterReadDataResponseJSON(rsp *DataResponse, iter *jsoniter.Iterator) {
	for l2Field := iter.ReadObject(); l2Field != ""; l2Field = iter.ReadObject() {
		switch l2Field {
		case "error":
			rsp.Error = errors.New(iter.ReadString())

		case "status":
			rsp.Status = Status(iter.ReadInt32())

		case "errorSource":
			rsp.ErrorSource = ErrorSource(iter.ReadString())

		case "frames":
			for iter.ReadArray() {
				frame := &data.Frame{}
				iter.ReadVal(frame)
				if iter.Error != nil {
					return
				}
				rsp.Frames = append(rsp.Frames, frame)
			}

		default:
			iter.ReportError("bind l2", "unexpected field: "+l2Field)
			return
		}
	}
}

func iterMarshalQueryDataResponse(r *QueryDataResponse) ([]byte, error) {
	cfg := jsoniter.ConfigCompatibleWithStandardLibrary
	stream := cfg.BorrowStream(nil)
	defer cfg.ReturnStream(stream)

	iterWriteQueryDataResponseJSON(r, stream)
	return append([]byte(nil), stream.Buffer()...), stream.Error
}

func iterUnmarshalQueryDataResponse(r *QueryDataResponse, b []byte) error {
	iter := jsoniter.ParseBytes(jsoniter.ConfigDefault, b)
	iterReadQueryDataResultsJSON(r, iter)
	return iter.Error
}

func iterMarshalDataResponse(r *DataResponse) ([]byte, error) {
	cfg := jsoniter.ConfigCompatibleWithStandardLibrary
	stream := cfg.BorrowStream(nil)
	defer cfg.ReturnStream(stream)

	iterWriteDataResponseJSON(r, stream)
	return append([]byte(nil), stream.Buffer()...), stream.Error
}

func iterDeepCopyDataResponse(r *DataResponse) *DataResponse {
	out := &DataResponse{}
	body, err := iterMarshalDataResponse(r)
	if err == nil {
		iter := jsoniter.ParseBytes(jsoniter.ConfigDefault, body)
		iterReadDataResponseJSON(out, iter)
	}
	return out
}
