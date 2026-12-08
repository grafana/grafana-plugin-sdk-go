// Package sdkjson holds the shared encoding/json/v2 plumbing for the SDK's hand-written codecs
// (frames, labels, query data responses), and the switch between those codecs and the
// json-iterator ones.
//
// The data and backend packages expose temporary ExperimentalJSONV2Options hooks
// to register streaming codecs explicitly, without adding methods to existing
// public types that could shadow overrides on embedding types.
//
// The json-iterator codecs are used unless the process starts with GF_PLUGIN_JSON_V2 set to a
// true value (see strconv.ParseBool). The setting is read once and applies to the whole process.
// Explicit experimental options override the process default for an individual call.
// Both write the same JSON values, so processes in either mode can read each other's output.
package sdkjson

import (
	"bytes"
	jsonv1 "encoding/json"
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"sync"
	"sync/atomic"

	jsoniter "github.com/json-iterator/go"
)

// EnvV2 is the environment variable that turns on the encoding/json/v2 codecs.
const EnvV2 = "GF_PLUGIN_JSON_V2"

var v2 atomic.Bool

func init() { //nolint:gochecknoinits
	on, _ := strconv.ParseBool(os.Getenv(EnvV2))
	v2.Store(on)
}

// V2 reports whether the encoding/json/v2 codecs are in use.
func V2() bool { return v2.Load() }

// SetV2 switches between the codecs and returns a function that restores the previous setting.
// It is meant for tests; values encoded before and after a switch are compatible.
func SetV2(on bool) (restore func()) {
	prev := v2.Swap(on)
	return func() { v2.Store(prev) }
}

// encodeOptions make the encoder write what encoding/json (v1) and json-iterator's
// ConfigCompatibleWithStandardLibrary wrote, so the wire format does not change.
var encodeOptions = json.JoinOptions(
	jsontext.AllowDuplicateNames(true),
	jsontext.EscapeForHTML(true),
	jsontext.EscapeForJS(true),
	jsontext.AllowInvalidUTF8(true),
)

// decodeOptions accept what json-iterator accepted: repeated names and invalid UTF-8.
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
func Marshal(write func(*jsontext.Encoder) error, opts ...json.Options) ([]byte, error) {
	s := encoders.Get().(*encodeState)
	s.buf.Reset()
	s.enc.Reset(&s.buf, encodeOptions, json.JoinOptions(opts...))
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
func Unmarshal(b []byte, read func(*jsontext.Decoder) error, opts ...json.Options) error {
	dec := decoders.Get().(*jsontext.Decoder)
	dec.Reset(bytes.NewBuffer(b), decodeOptions, json.JoinOptions(opts...)) // a *bytes.Buffer is read in place, without a copy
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

// IterWriteV2 writes a value with a v2 codec into a json-iterator stream, so json-iterator
// callers get the same output as encoding/json while V2 is on.
func IterWriteV2(stream *jsoniter.Stream, write func(*jsontext.Encoder) error, opts ...json.Options) {
	b, err := Marshal(write, opts...)
	if err != nil {
		stream.Error = err
		return
	}
	stream.WriteRaw(string(b))
}

// IterReadV2 reads the next value from a json-iterator iterator with a v2 codec and reports
// whether it succeeded; on failure the iterator's error is set.
func IterReadV2(iter *jsoniter.Iterator, read func(*jsontext.Decoder) error, opts ...json.Options) bool {
	b := iter.SkipAndReturnBytes()
	if iter.Error != nil {
		return false
	}
	if err := Unmarshal(b, read, opts...); err != nil {
		iter.Error = err
		return false
	}
	return true
}

// WithCodecs adds streaming codecs without dropping those supplied by another SDK package.
func WithCodecs(base json.Options, marshalers *json.Marshalers, unmarshalers *json.Unmarshalers) json.Options {
	baseMarshalers, _ := json.GetOption(base, json.WithMarshalers)
	baseUnmarshalers, _ := json.GetOption(base, json.WithUnmarshalers)
	return json.JoinOptions(base,
		json.WithMarshalers(json.JoinMarshalers(marshalers, baseMarshalers)),
		json.WithUnmarshalers(json.JoinUnmarshalers(unmarshalers, baseUnmarshalers)),
	)
}
