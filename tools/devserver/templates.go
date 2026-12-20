package devserver

import (
	"bytes"
	"encoding/base64"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io"
	"strings"
	"text/template"
)

// Templates let request files, and anything typed in the UI, take values from the dev server's
// environment, such as secrets that should not be written down:
//
//	{"headers": {"Authorization": ["Bearer ${{ .Env.API_TOKEN }}"]}}
//
// They are Go text/templates with the delimiters ${{ and }}, which leave Prometheus legend
// formats ({{instance}}) and Grafana dashboard variables (${var}) alone. Only JSON string values
// are templates, and the dev server renders them when it sends a request, so the values never
// reach the browser. A template has:
//
//	.Env.NAME                  the variable NAME; an error if it is not set
//	env `NAME`                 the same
//	env `NAME` `default`       the variable NAME, or default if it is not set
//	base64 `text`              text in standard base64, as for basic authentication
//
// Inside a JSON string, quote template strings with backquotes, or escape the double quotes.
const (
	templateStart = "${{"
	templateEnd   = "}}"
)

// templateData is the data a template is executed with.
type templateData struct {
	Env map[string]string
}

// renderer renders the templates in requests.
type renderer struct {
	// environ returns the environment, as os.Environ does.
	environ func() []string
}

// render renders each JSON string value in raw that holds a template, and returns raw with the
// results. It returns raw itself if it has no templates.
func (r renderer) render(raw jsontext.Value) (jsontext.Value, error) {
	if !bytes.Contains(raw, []byte(templateStart)) {
		return raw, nil
	}
	data := templateData{Env: r.env()}
	dec := jsontext.NewDecoder(bytes.NewReader(raw))
	var out bytes.Buffer
	enc := jsontext.NewEncoder(&out)
	for {
		tok, err := dec.ReadToken()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		if tok.Kind() == '"' && strings.Contains(tok.String(), templateStart) {
			s, err := renderString(tok.String(), data)
			if err != nil {
				return nil, fmt.Errorf("template at %q: %w", dec.StackPointer(), err)
			}
			tok = jsontext.String(s)
		}
		if err := enc.WriteToken(tok); err != nil {
			return nil, err
		}
	}
	return bytes.TrimSpace(out.Bytes()), nil
}

// decrypted renders the __decrypted templates of a saved resource's secure values.
func (r renderer) decrypted(templates map[string]string) (map[string]string, error) {
	data := templateData{Env: r.env()}
	values := make(map[string]string, len(templates))
	for key, t := range templates {
		value, err := renderString(t, data)
		if err != nil {
			return nil, fmt.Errorf("secure.%s.%s: %w", key, decryptedField, err)
		}
		values[key] = value
	}
	return values, nil
}

func (r renderer) env() map[string]string {
	env := make(map[string]string)
	for _, kv := range r.environ() {
		if name, value, ok := strings.Cut(kv, "="); ok {
			env[name] = value
		}
	}
	return env
}

func renderString(s string, data templateData) (string, error) {
	t, err := template.New("").
		Delims(templateStart, templateEnd).
		Option("missingkey=error").
		Funcs(template.FuncMap{
			"env": func(name string, fallback ...string) (string, error) {
				if v, ok := data.Env[name]; ok {
					return v, nil
				}
				if len(fallback) > 0 {
					return fallback[0], nil
				}
				return "", fmt.Errorf("the environment variable %s is not set", name)
			},
			"base64": func(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) },
		}).
		Parse(s)
	if err != nil {
		return "", err
	}
	var out strings.Builder
	if err := t.Execute(&out, data); err != nil {
		return "", missingEnv(err)
	}
	return out.String(), nil
}

// missingEnv shortens text/template's error for a missing .Env key, which names the map but not
// what to do.
func missingEnv(err error) error {
	msg := err.Error()
	if _, key, ok := strings.Cut(msg, `map has no entry for key "`); ok {
		key, _, _ = strings.Cut(key, `"`)
		return fmt.Errorf("the environment variable %s is not set", key)
	}
	return err
}
