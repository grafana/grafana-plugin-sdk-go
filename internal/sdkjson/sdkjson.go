// Package sdkjson holds the shared encoding/json/v2 plumbing for the SDK's hand-written JSON codecs
// (frames, labels, query data responses and queries).
//
// The codecs write what encoding/json (v1) writes for the same values, so the wire format does not
// depend on which JSON API a caller uses. Types register them as MarshalJSONTo and
// UnmarshalJSONFrom methods, which encoding/json and encoding/json/v2 both call; their MarshalJSON
// and UnmarshalJSON methods run the same codecs through Marshal and Unmarshal.
package sdkjson

import (
	"bytes"
	jsonv1 "encoding/json"
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"sync"
)

// encodeOptions make the encoder write what encoding/json (v1) writes.
var encodeOptions = json.JoinOptions(
	jsontext.AllowDuplicateNames(true),
	jsontext.EscapeForHTML(true),
	jsontext.EscapeForJS(true),
	jsontext.AllowInvalidUTF8(true),
)

// decodeOptions accept what encoding/json (v1) accepts: repeated names and invalid UTF-8.
// Skipping the duplicate-name check is also faster.
var decodeOptions = json.JoinOptions(
	jsontext.AllowDuplicateNames(true),
	jsontext.AllowInvalidUTF8(true),
)

// V1 is used for nested values with struct tags written for encoding/json v1 (FrameMeta,
// FieldConfig, query models), so omitempty, nil slices and maps keep their v1 meaning
// whichever API the caller used.
var V1 = jsonv1.DefaultOptionsV1()

type encodeState struct {
	buf bytes.Buffer
	enc jsontext.Encoder
}

var encoders = sync.Pool{New: func() any { return new(encodeState) }}

// Marshal runs write against a pooled encoder and returns a copy of what it wrote.
func Marshal(write func(*jsontext.Encoder) error) ([]byte, error) {
	s := encoders.Get().(*encodeState)
	s.buf.Reset()
	s.enc.Reset(&s.buf, encodeOptions)
	err := write(&s.enc)
	var out []byte
	if err == nil {
		// The encoder ends each top-level value with a newline; Marshal does not.
		out = bytes.Clone(bytes.TrimSuffix(s.buf.Bytes(), []byte("\n")))
	}
	s.enc.Reset(io.Discard)
	if s.buf.Cap() <= 1<<20 { // don't keep very large buffers alive
		encoders.Put(s)
	}
	return out, err
}

var decoders = sync.Pool{New: func() any { return new(jsontext.Decoder) }}

// Unmarshal runs read against a pooled decoder over b and reports any data after the value.
func Unmarshal(b []byte, read func(*jsontext.Decoder) error) error {
	dec := decoders.Get().(*jsontext.Decoder)
	dec.Reset(bytes.NewBuffer(b), decodeOptions) // a *bytes.Buffer is read in place, without a copy
	defer func() {
		dec.Reset(empty) // drop the reference to b
		decoders.Put(dec)
	}()

	if err := read(dec); err != nil {
		return err
	}
	if _, err := dec.ReadToken(); !errors.Is(err, io.EOF) {
		if err != nil {
			return err
		}
		return errors.New("invalid character after top-level value")
	}
	return nil
}

var empty = bytes.NewReader(nil)

// NewDecoder returns a decoder with the options the SDK codecs use.
func NewDecoder(r io.Reader) *jsontext.Decoder {
	return jsontext.NewDecoder(r, decodeOptions)
}

// ReadObject reads an object and calls field for each name; the value is read by field.
// A null is accepted and reads nothing.
func ReadObject(dec *jsontext.Decoder, field func(name string) error) error {
	tok, err := dec.ReadToken()
	if err != nil {
		return err
	}
	switch tok.Kind() {
	case 'n':
		return nil
	case '{':
	default:
		return fmt.Errorf("expected an object, found %v", tok.Kind())
	}
	for {
		tok, err := dec.ReadToken()
		if err != nil {
			return err
		}
		if tok.Kind() == '}' {
			return nil
		}
		if err := field(tok.String()); err != nil {
			return err
		}
	}
}

// ReadArray reads an array and calls item for each element; the element is read by item.
// A null is accepted and reads nothing.
func ReadArray(dec *jsontext.Decoder, item func() error) error {
	tok, err := dec.ReadToken()
	if err != nil {
		return err
	}
	switch tok.Kind() {
	case 'n':
		return nil
	case '[':
	default:
		return fmt.Errorf("expected an array, found %v", tok.Kind())
	}
	for {
		switch dec.PeekKind() {
		case ']':
			_, err := dec.ReadToken()
			return err
		case 0: // a read or syntax error; ReadToken reports it
			if _, err := dec.ReadToken(); err != nil {
				return err
			}
			return io.ErrUnexpectedEOF
		}
		if err := item(); err != nil {
			return err
		}
	}
}

// ReadNull consumes a null if one is next and reports whether it did.
func ReadNull(dec *jsontext.Decoder) (bool, error) {
	if dec.PeekKind() != 'n' {
		return false, nil
	}
	_, err := dec.ReadToken()
	return true, err
}

// Writer wraps an encoder and keeps the first error, so a sequence of writes can be checked once.
type Writer struct {
	Enc *jsontext.Encoder
	err error
}

func NewWriter(enc *jsontext.Encoder) *Writer { return &Writer{Enc: enc} }

// Err returns the first error from any write.
func (w *Writer) Err() error { return w.err }

// Fail records err if no error was recorded yet.
func (w *Writer) Fail(err error) {
	if w.err == nil {
		w.err = err
	}
}

func (w *Writer) Token(t jsontext.Token) {
	if w.err == nil {
		w.err = w.Enc.WriteToken(t)
	}
}

func (w *Writer) BeginObject()     { w.Token(jsontext.BeginObject) }
func (w *Writer) EndObject()       { w.Token(jsontext.EndObject) }
func (w *Writer) BeginArray()      { w.Token(jsontext.BeginArray) }
func (w *Writer) EndArray()        { w.Token(jsontext.EndArray) }
func (w *Writer) Null()            { w.Token(jsontext.Null) }
func (w *Writer) Name(name string) { w.Token(jsontext.String(name)) }
func (w *Writer) String(s string)  { w.Token(jsontext.String(s)) }
func (w *Writer) Bool(b bool)      { w.Token(jsontext.Bool(b)) }
func (w *Writer) Int(i int64)      { w.Token(jsontext.Int(i)) }
func (w *Writer) Raw(v []byte)     { w.Do(func(enc *jsontext.Encoder) error { return enc.WriteValue(v) }) }
func (w *Writer) Do(write func(*jsontext.Encoder) error) {
	if w.err == nil {
		w.err = write(w.Enc)
	}
}

// Value marshals v with v1 semantics (see V1).
func (w *Writer) Value(v any) {
	if w.err == nil {
		w.err = json.MarshalEncode(w.Enc, v, V1)
	}
}
