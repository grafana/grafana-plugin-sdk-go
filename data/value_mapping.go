package data

import (
	"encoding/json"
	"fmt"
	"maps"
	"strings"

	jsoniter "github.com/json-iterator/go"

	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/sdkjson"
)

// MappingType see https://github.com/grafana/grafana/blob/main/packages/grafana-data/src/types/valueMapping.ts
type mappingType string

const (
	valueToText  mappingType = "value"
	rangeToText  mappingType = "range"
	specialValue mappingType = "special"
)

type SpecialValueMatch string

const (
	SpecialValueTrue       SpecialValueMatch = "true"
	SpecialValueFalse      SpecialValueMatch = "false"
	SpecialValueNull       SpecialValueMatch = "null"
	SpecialValueNaN        SpecialValueMatch = "nan"
	SpecialValueNullAndNaN SpecialValueMatch = "null+nan"
	SpecialValueEmpty      SpecialValueMatch = "empty"
)

// ValueMappingResult is the results from mapping a value
type ValueMappingResult struct {
	Text  string `json:"text,omitempty"`
	Color string `json:"color,omitempty"`
	Index int    `json:"index,omitempty"` // just used ofr ui ordering
}

// ValueMapping allows mapping input values to text and color
type ValueMapping interface {
	getType() mappingType
}

type ValueMappings []ValueMapping

type valueMappingJSON struct {
	Type    mappingType     `json:"type"`
	Options json.RawMessage `json:"options"`
}

// MarshalJSON writes the results as json
func (m ValueMappings) MarshalJSON() ([]byte, error) {
	if !sdkjson.V2() {
		return iterMarshalValueMappings(m)
	}
	return m.marshalJSONV2()
}

func (m ValueMappings) marshalJSONV2() ([]byte, error) {
	out := make([]valueMappingJSON, len(m))
	for i, v := range m {
		options, err := json.Marshal(v)
		if err != nil {
			return nil, err
		}
		out[i] = valueMappingJSON{Type: v.getType(), Options: options}
	}
	return json.Marshal(out)
}

// UnmarshalJSON will read JSON into the appropriate go types
func (m *ValueMappings) UnmarshalJSON(b []byte) error {
	if !sdkjson.V2() {
		return iterUnmarshalValueMappings(m, b)
	}
	return m.unmarshalJSONV2(b)
}

func (m *ValueMappings) unmarshalJSONV2(b []byte) error {
	var items []valueMappingJSON
	if err := json.Unmarshal(b, &items); err != nil {
		return err
	}
	var mappings ValueMappings
	for _, item := range items {
		var mapper ValueMapping
		switch item.Type {
		case valueToText:
			mapper = &ValueMapper{}
		case rangeToText:
			mapper = &RangeValueMapper{}
		case specialValue:
			mapper = &SpecialValueMapper{}
		default:
			return fmt.Errorf("unknown mapping type: %s", item.Type)
		}
		if err := json.Unmarshal(item.Options, mapper); err != nil {
			return err
		}
		switch v := mapper.(type) { // the mappings are stored as values
		case *ValueMapper:
			mappings = append(mappings, *v)
		case *RangeValueMapper:
			mappings = append(mappings, *v)
		case *SpecialValueMapper:
			mappings = append(mappings, *v)
		}
	}
	*m = mappings
	return nil
}

func iterMarshalValueMappings(m ValueMappings) ([]byte, error) {
	cfg := jsoniter.ConfigCompatibleWithStandardLibrary
	stream := cfg.BorrowStream(nil)
	defer cfg.ReturnStream(stream)

	stream.WriteArrayStart()
	for idx, v := range m {
		if idx > 0 {
			stream.WriteMore()
		}

		stream.WriteObjectStart()
		stream.WriteObjectField("type")
		stream.WriteString(string(v.getType()))

		stream.WriteMore()
		stream.WriteObjectField("options")
		stream.WriteVal(v)
		stream.WriteObjectEnd()
	}

	stream.WriteArrayEnd()
	return append([]byte(nil), stream.Buffer()...), stream.Error
}

func iterUnmarshalValueMappings(m *ValueMappings, b []byte) error {
	iter := jsoniter.ParseBytes(jsoniter.ConfigDefault, b)
	var mappings ValueMappings

	for iter.ReadArray() {
		var objMap map[string]json.RawMessage
		iter.ReadVal(&objMap)
		mt := mappingType(strings.Trim(string(objMap["type"]), `"`))

		switch mt {
		case valueToText:
			var mapper ValueMapper
			err := json.Unmarshal(objMap["options"], &mapper)
			if err != nil {
				return err
			}
			mappings = append(mappings, mapper)
		case rangeToText:
			var mapper RangeValueMapper
			err := json.Unmarshal(objMap["options"], &mapper)
			if err != nil {
				return err
			}
			mappings = append(mappings, mapper)
		case specialValue:
			var mapper SpecialValueMapper
			err := json.Unmarshal(objMap["options"], &mapper)
			if err != nil {
				return err
			}
			mappings = append(mappings, mapper)
		default:
			return fmt.Errorf("unknown mapping type: %s", mt)
		}
	}

	*m = mappings
	return iter.Error
}

func (m ValueMappings) clone() ValueMappings {
	if m == nil {
		return nil
	}
	out := make(ValueMappings, len(m))
	for i, v := range m {
		switch v := v.(type) {
		case ValueMapper:
			out[i] = maps.Clone(v)
		case *ValueMapper:
			if v != nil {
				c := maps.Clone(*v)
				out[i] = &c
			} else {
				out[i] = v
			}
		case RangeValueMapper:
			v.From, v.To = clonePtr(v.From), clonePtr(v.To)
			out[i] = v
		case *RangeValueMapper:
			if v != nil {
				c := *v
				c.From, c.To = clonePtr(v.From), clonePtr(v.To)
				out[i] = &c
			} else {
				out[i] = v
			}
		case *SpecialValueMapper:
			out[i] = clonePtr(v)
		default:
			out[i] = v
		}
	}
	return out
}

// ValueMapper converts one set of strings to another
type ValueMapper map[string]ValueMappingResult

func (m ValueMapper) getType() mappingType {
	return valueToText
}

type SpecialValueMapper struct {
	Match  SpecialValueMatch  `json:"match"`
	Result ValueMappingResult `json:"result"`
}

func (m SpecialValueMapper) getType() mappingType {
	return specialValue
}

type RangeValueMapper struct {
	From   *ConfFloat64       `json:"from,omitempty"`
	To     *ConfFloat64       `json:"to,omitempty"`
	Result ValueMappingResult `json:"result"`
}

func (m RangeValueMapper) getType() mappingType {
	return rangeToText
}

// Make sure each type implements all required interfaces
var (
	_ ValueMapping = (*ValueMapper)(nil)
	_ ValueMapping = (*RangeValueMapper)(nil)
	_ ValueMapping = (*SpecialValueMapper)(nil)
)
