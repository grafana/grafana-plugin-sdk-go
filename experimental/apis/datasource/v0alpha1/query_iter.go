package v0alpha1

// The json-iterator codecs, used unless GF_PLUGIN_JSON_V2 is set (see internal/sdkjson).
// query.go has the encoding/json/v2 codecs; both write the same JSON values.

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"unsafe"

	j "github.com/json-iterator/go"

	"github.com/grafana/grafana-plugin-sdk-go/v3/data/utils/jsoniter"
	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/sdkjson"
)

func init() { //nolint:gochecknoinits
	jsoniter.RegisterTypeEncoder("v0alpha1.DataQuery", &genericQueryCodec{})
	jsoniter.RegisterTypeDecoder("v0alpha1.DataQuery", &genericQueryCodec{})
	jsoniter.RegisterTypeDecoder("v0alpha1.DataSourceRef", &datasourceRefCodec{})
}

type genericQueryCodec struct{}
type datasourceRefCodec struct{}

func (codec *genericQueryCodec) IsEmpty(_ unsafe.Pointer) bool {
	return false
}

func (codec *genericQueryCodec) Encode(ptr unsafe.Pointer, stream *j.Stream) {
	q := (*DataQuery)(ptr)
	if sdkjson.V2() {
		sdkjson.IterWriteV2(stream, q.marshalJSONTo, jsonV2Options)
		return
	}
	iterWriteQuery(q, stream)
}

func (codec *genericQueryCodec) Decode(ptr unsafe.Pointer, iter *j.Iterator) {
	q := DataQuery{}
	if sdkjson.V2() {
		if sdkjson.IterReadV2(iter, q.unmarshalJSONFrom, jsonV2Options) {
			*((*DataQuery)(ptr)) = q
		}
		return
	}
	err := q.iterReadQuery(jsoniter.NewIterator(iter))
	if err != nil {
		// keep existing iter error if it exists
		if iter.Error == nil {
			iter.Error = err
		}
		return
	}
	*((*DataQuery)(ptr)) = q
}

// Long ago dashboards referenced data sources with only the name
func (codec *datasourceRefCodec) Decode(ptr unsafe.Pointer, iter *j.Iterator) {
	q := DataSourceRef{}
	if sdkjson.V2() {
		if sdkjson.IterReadV2(iter, q.unmarshalJSONFrom, jsonV2Options) {
			*((*DataSourceRef)(ptr)) = q
		}
		return
	}
	switch iter.WhatIsNext() {
	case j.StringValue:
		q.UID = iter.ReadString()
	case j.ObjectValue:
		for field := iter.ReadObject(); field != ""; field = iter.ReadObject() {
			if iter.Error != nil {
				return
			}
			switch field {
			case "type":
				q.Type = iter.ReadString()
			case "uid":
				q.UID = iter.ReadString()
			case "apiVersion":
				q.APIVersion = iter.ReadString()
			default:
				_ = iter.Read() // ignore unused properties
			}
		}
	default:
		iter.Error = fmt.Errorf("expected string or object")
		return
	}
	*((*DataSourceRef)(ptr)) = q
}

func iterMarshalQuery(g DataQuery) ([]byte, error) {
	cfg := j.ConfigCompatibleWithStandardLibrary
	stream := cfg.BorrowStream(nil)
	defer cfg.ReturnStream(stream)

	iterWriteQuery(&g, stream)
	return append([]byte(nil), stream.Buffer()...), stream.Error
}

func iterUnmarshalQuery(g *DataQuery, b []byte) error {
	iter, err := jsoniter.ParseBytes(jsoniter.ConfigDefault, b)
	if err != nil {
		return err
	}
	return g.iterReadQuery(iter)
}

func iterUnmarshalDataSourceRef(g *DataSourceRef, b []byte) error {
	iter, err := jsoniter.ParseBytes(jsoniter.ConfigDefault, b)
	if err != nil {
		return err
	}
	return iter.Unmarshal(b, g)
}

func iterWriteQuery(g *DataQuery, stream *j.Stream) {
	q := g.CommonQueryProperties
	stream.WriteObjectStart()
	stream.WriteObjectField(refIDKey)
	stream.WriteVal(g.RefID)

	if q.ResultAssertions != nil {
		stream.WriteMore()
		stream.WriteObjectField(resultAssertionsKey)
		stream.WriteVal(g.ResultAssertions)
	}

	if q.TimeRange != nil {
		stream.WriteMore()
		stream.WriteObjectField(timeRangeKey)
		stream.WriteVal(g.TimeRange)
	}

	if q.Datasource != nil {
		stream.WriteMore()
		stream.WriteObjectField(datasourceKey)
		stream.WriteVal(g.Datasource)
	}

	if q.DatasourceID > 0 {
		stream.WriteMore()
		stream.WriteObjectField(datasourceIDKey)
		stream.WriteVal(g.DatasourceID)
	}

	if q.QueryType != "" {
		stream.WriteMore()
		stream.WriteObjectField(queryTypeKey)
		stream.WriteVal(g.QueryType)
	}

	if q.MaxDataPoints > 0 {
		stream.WriteMore()
		stream.WriteObjectField(maxDataPointsKey)
		stream.WriteVal(g.MaxDataPoints)
	}

	if q.IntervalMS > 0 {
		stream.WriteMore()
		stream.WriteObjectField(intervalMsKey)
		stream.WriteVal(g.IntervalMS)
	}

	if q.Hide {
		stream.WriteMore()
		stream.WriteObjectField(hideKey)
		stream.WriteVal(g.Hide)
	}

	// The additional properties
	if g.additional != nil {
		// we must sort the map-keys to always produce the same JSON
		keys := slices.Sorted(maps.Keys(g.additional))

		for _, k := range keys {
			v := g.additional[k]
			stream.WriteMore()
			stream.WriteObjectField(k)
			stream.WriteVal(v)
		}
	}
	stream.WriteObjectEnd()
}

func (g *DataQuery) iterReadQuery(iter *jsoniter.Iterator) error {
	return g.CommonQueryProperties.iterReadQuery(iter, func(key string, iter *jsoniter.Iterator) error {
		if g.additional == nil {
			g.additional = make(map[string]any)
		}
		v, err := iter.Read()
		g.additional[key] = v
		return err
	})
}

func (g *CommonQueryProperties) iterReadQuery(iter *jsoniter.Iterator,
	processUnknownKey func(key string, iter *jsoniter.Iterator) error,
) error {
	var err error
	var next j.ValueType
	field := ""
	for field, err = iter.ReadObject(); field != ""; field, err = iter.ReadObject() {
		switch field {
		case refIDKey:
			g.RefID, err = iter.ReadString()
		case resultAssertionsKey:
			err = iter.ReadVal(&g.ResultAssertions)
		case timeRangeKey:
			err = iter.ReadVal(&g.TimeRange)
		case datasourceKey:
			// Old datasource values may just be a string
			err = iter.ReadVal(&g.Datasource)

		case datasourceIDKey:
			g.DatasourceID, err = iter.ReadInt64()
		case queryTypeKey:
			g.QueryType, err = iter.ReadString()
		case maxDataPointsKey:
			next, err = iter.WhatIsNext()
			if err != nil {
				return err
			}
			switch next {
			case j.StringValue:
				var v string
				v, err = iter.ReadString()
				if err == nil {
					g.MaxDataPoints, err = strconv.ParseInt(v, 10, 64)
				}
			case j.NumberValue:
				g.MaxDataPoints, err = iter.ReadInt64()
			default:
				return fmt.Errorf("expected number or string for maxDataPoints")
			}
		case intervalMsKey:
			g.IntervalMS, err = iter.ReadFloat64()
		case hideKey:
			g.Hide, err = iter.ReadBool()
		default:
			err = processUnknownKey(field, iter)
		}
		if err != nil {
			return err
		}
	}
	return err
}
