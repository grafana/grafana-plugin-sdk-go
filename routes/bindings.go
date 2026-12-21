package routes

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"unicode/utf8"

	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/apistatus"
)

// DecodeQuery fills a generated parameter struct from a URL's RawQuery.
// JSON field names select parameters. Only slices accept repeated values.
// Omitted optional fields keep their existing values.
func DecodeQuery(raw string, dst any, required ...string) error {
	query, err := url.ParseQuery(raw)
	if err != nil {
		return errors.New("invalid query")
	}
	for _, name := range required {
		if !query.Has(name) {
			return fmt.Errorf("missing query parameter %s", name)
		}
	}
	obj := reflect.ValueOf(dst)
	if obj.Kind() != reflect.Pointer || obj.Elem().Kind() != reflect.Struct {
		return errors.New("query destination must be a non-nil pointer to a struct")
	}
	obj = obj.Elem()
	typ := obj.Type()
	for i := range typ.NumField() {
		field := typ.Field(i)
		name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
		if !field.IsExported() || name == "-" {
			continue
		}
		if name == "" {
			name = field.Name
		}
		values := query[name]
		if len(values) == 0 {
			continue
		}
		if err := setQueryField(obj.Field(i), values); err != nil {
			return fmt.Errorf("query parameter %s: %w", name, err)
		}
	}
	return nil
}

func setQueryField(field reflect.Value, values []string) error {
	if field.Kind() == reflect.Pointer {
		value := reflect.New(field.Type().Elem())
		if err := setQueryField(value.Elem(), values); err != nil {
			return err
		}
		field.Set(value)
		return nil
	}
	if field.Kind() == reflect.Slice {
		items := reflect.MakeSlice(field.Type(), len(values), len(values))
		for i, value := range values {
			if err := setQueryValue(items.Index(i), value); err != nil {
				return err
			}
		}
		field.Set(items)
		return nil
	}
	if len(values) != 1 {
		return errors.New("multiple values for a scalar")
	}
	return setQueryValue(field, values[0])
}

func setQueryValue(dst reflect.Value, value string) error {
	switch dst.Kind() {
	case reflect.String:
		if !utf8.ValidString(value) {
			return errors.New("invalid UTF-8")
		}
		dst.SetString(value)
	case reflect.Bool:
		switch strings.TrimSpace(value) {
		case "true":
			dst.SetBool(true)
		case "false":
			dst.SetBool(false)
		default:
			return errors.New("invalid boolean")
		}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
		reflect.Float32, reflect.Float64:
		// Keep the same number grammar and overflow checks as a JSON body.
		if strings.TrimSpace(value) == "null" || json.Unmarshal([]byte(value), dst.Addr().Interface()) != nil {
			return errors.New("invalid number")
		}
	default:
		return errors.New("expected a string, boolean or number")
	}
	return nil
}

// WriteJSON sends a JSON route result or a resource status error. An error
// without a public API status produces a generic HTTP 500 response.
func WriteJSON(w http.ResponseWriter, result any, err error) {
	code := http.StatusOK
	if err != nil {
		status, ok := apistatus.FromError(err)
		if !ok {
			http.Error(w, "internal server error", http.StatusInternalServerError)
			return
		}
		s := status.Status()
		if s.Code < 400 || s.Code > 599 {
			http.Error(w, "internal server error", http.StatusInternalServerError)
			return
		}
		s.APIVersion, s.Kind = "v1", "Status"
		code, result = int(s.Code), s
	}
	data, err := json.Marshal(result)
	if err != nil {
		http.Error(w, "invalid JSON response", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_, _ = w.Write(data)
}
