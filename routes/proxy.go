package routes

import (
	"bytes"
	jsonv1 "encoding/json"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"text/template"

	"github.com/grafana/authlib/types"
	"golang.org/x/net/http/httpguts"
	"k8s.io/kube-openapi/pkg/spec3"
)

// ProxyTarget contains the plugin proxy options of an OpenAPI operation. Its
// path and method are supplied by the operation. Template values are resolved
// against the parent resource at runtime.
type ProxyTarget struct {
	ReqRole   types.RoleType  `json:"reqRole,omitempty"`
	ReqAction string          `json:"reqAction,omitempty"`
	URL       string          `json:"url,omitempty"`
	URLParams []ProxyURLParam `json:"urlParams,omitempty"`
	Headers   []ProxyHeader   `json:"headers,omitempty"`
	// AuthType selects the upstream token provider. When empty, TokenAuth takes
	// precedence over JwtTokenAuth; neither means no token is added.
	AuthType     string            `json:"authType,omitempty"`
	TokenAuth    *ProxyTokenAuth   `json:"tokenAuth,omitempty"`
	JwtTokenAuth *ProxyTokenAuth   `json:"jwtTokenAuth,omitempty"`
	Body         jsonv1.RawMessage `json:"body,omitempty"`
}

type ProxyURLParam struct {
	Name    string `json:"name"`
	Content string `json:"content"`
}

type ProxyHeader struct {
	Name    string `json:"name"`
	Content string `json:"content"`
}

type ProxyTokenAuth struct {
	URL    string            `json:"url,omitempty"`
	Scopes []string          `json:"scopes,omitempty"`
	Params map[string]string `json:"params,omitempty"`
}

const (
	// ProxyAuthTypeAzure uses TokenAuth with Azure managed identity or client-secret credentials.
	ProxyAuthTypeAzure = "azure"
	// ProxyAuthTypeGCE uses Google application default credentials and JwtTokenAuth's scopes.
	ProxyAuthTypeGCE = "gce"
	// ProxyAuthTypeJWT uses Google service-account credentials from JwtTokenAuth.
	ProxyAuthTypeJWT = "jwt"
)

// ProxyTargetFromOperation decodes and validates ExtensionProxy, if present.
// Validation parses templates without executing them, since settings and secrets
// are only available to the server handling the request.
func ProxyTargetFromOperation(op *spec3.Operation) (*ProxyTarget, bool, error) {
	if op == nil {
		return nil, false, nil
	}
	raw, ok := op.Extensions[ExtensionProxy]
	if !ok {
		return nil, false, nil
	}
	target, err := decodeProxyTarget(raw)
	if err == nil {
		err = target.normalize()
	}
	if err == nil {
		err = target.validate()
	}
	if err != nil {
		return nil, true, fmt.Errorf("invalid %s: %w", ExtensionProxy, err)
	}
	return target, true, nil
}

func decodeProxyTarget(raw any) (*ProxyTarget, error) {
	var data []byte
	switch value := raw.(type) {
	case ProxyTarget:
		// Re-encoding a body can escape characters inside template expressions,
		// changing comparisons and other template behavior.
		return &value, nil
	case *ProxyTarget:
		if value == nil {
			return nil, errors.New("must be an object")
		}
		target := *value
		return &target, nil
	case jsonv1.RawMessage:
		data = value
	default:
		var err error
		data, err = json.Marshal(raw)
		if err != nil {
			return nil, err
		}
	}
	var target *ProxyTarget
	err := json.Unmarshal(data, &target, json.RejectUnknownMembers(true))
	if err != nil {
		return nil, err
	}
	if target == nil {
		return nil, errors.New("must be an object")
	}
	// JSON decoding accepts null for strings and list entries as zero values.
	// Reject those declarations instead of silently dropping an access check.
	var fields map[string]any
	if err := json.Unmarshal(data, &fields, json.WithUnmarshalers(json.UnmarshalFromFunc(func(dec *jsontext.Decoder, value *any) error {
		if dec.PeekKind() != '0' {
			return errors.ErrUnsupported
		}
		raw, err := dec.ReadValue()
		if err == nil {
			*value = jsonv1.Number(raw)
		}
		return err
	}))); err != nil {
		return nil, err
	}
	delete(fields, "body") // A body can be any JSON value, including null.
	if err := rejectProxyNulls(fields, ""); err != nil {
		return nil, err
	}
	for _, field := range []string{"headers", "urlParams"} {
		entries, ok := fields[field].([]any)
		if !ok {
			continue
		}
		for i, entry := range entries {
			values, ok := entry.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("%s[%d] must be an object", field, i)
			}
			if _, ok := values["content"]; !ok {
				return nil, fmt.Errorf("%s[%d].content is required", field, i)
			}
		}
	}
	return target, nil
}

// normalize canonicalizes the role (so typed targets accept the same lowercase
// roles as JSON ones) and undoes HTML escaping in the body. json.Marshal escapes
// <, > and & inside RawMessage values, which would change what a body template
// compares against. The replacement is textual, so number precision is kept.
func (p *ProxyTarget) normalize() error {
	if p.ReqRole != "" {
		role := p.ReqRole
		if err := role.UnmarshalText([]byte(role)); err != nil {
			return fmt.Errorf("invalid reqRole %q", p.ReqRole)
		}
		p.ReqRole = role
	}
	p.Body = unescapeHTMLJSON(p.Body)
	return nil
}

var htmlEscapes = map[string]byte{`\u003c`: '<', `\u003e`: '>', `\u0026`: '&'}

func unescapeHTMLJSON(data jsonv1.RawMessage) jsonv1.RawMessage {
	if len(data) == 0 || !bytes.Contains(data, []byte(`\u00`)) {
		return data
	}
	out := make([]byte, 0, len(data))
	for i := 0; i < len(data); i++ {
		if data[i] == '\\' && i+1 < len(data) {
			if i+6 <= len(data) {
				if c, ok := htmlEscapes[strings.ToLower(string(data[i:i+6]))]; ok {
					out = append(out, c)
					i += 5
					continue
				}
			}
			// Copy any other escape pair verbatim so `\\u003c` stays escaped.
			out = append(out, data[i], data[i+1])
			i++
			continue
		}
		out = append(out, data[i])
	}
	return out
}

func rejectProxyNulls(value any, path string) error {
	switch v := value.(type) {
	case nil:
		return fmt.Errorf("%s must not be null", path)
	case map[string]any:
		for _, key := range slices.Sorted(maps.Keys(v)) {
			child := key
			if path != "" {
				child = path + "." + key
			}
			if err := rejectProxyNulls(v[key], child); err != nil {
				return err
			}
		}
	case []any:
		for i, entry := range v {
			if err := rejectProxyNulls(entry, fmt.Sprintf("%s[%d]", path, i)); err != nil {
				return err
			}
		}
	default:
		return nil
	}
	return nil
}

func (p ProxyTarget) validate() error {
	if len(p.Body) > 0 && !p.Body.IsValid() {
		return errors.New("body must be valid JSON")
	}
	if p.ReqRole != "" && !p.ReqRole.IsValid() {
		return fmt.Errorf("invalid reqRole %q", p.ReqRole)
	}
	switch p.AuthType {
	case "":
	case ProxyAuthTypeAzure:
		if p.TokenAuth == nil {
			return errors.New("authType azure requires tokenAuth")
		}
	case ProxyAuthTypeGCE, ProxyAuthTypeJWT:
		if p.JwtTokenAuth == nil {
			return fmt.Errorf("authType %s requires jwtTokenAuth", p.AuthType)
		}
	default:
		return errors.New("authType must be azure, gce, or jwt")
	}
	if err := validateProxyTemplate("url", p.URL); err != nil {
		return err
	}
	for i, header := range p.Headers {
		if !httpguts.ValidHeaderFieldName(header.Name) {
			return fmt.Errorf("headers[%d].name must be a valid HTTP header name", i)
		}
		if err := validateProxyTemplate(fmt.Sprintf("headers[%d].content", i), header.Content); err != nil {
			return err
		}
	}
	for i, param := range p.URLParams {
		if param.Name == "" {
			return fmt.Errorf("urlParams[%d].name must not be empty", i)
		}
		if err := validateProxyTemplate(fmt.Sprintf("urlParams[%d].name", i), param.Name); err != nil {
			return err
		}
		if err := validateProxyTemplate(fmt.Sprintf("urlParams[%d].content", i), param.Content); err != nil {
			return err
		}
	}
	for _, entry := range []struct {
		name string
		auth *ProxyTokenAuth
	}{{"tokenAuth", p.TokenAuth}, {"jwtTokenAuth", p.JwtTokenAuth}} {
		if entry.auth == nil {
			continue
		}
		if err := validateProxyTemplate(entry.name+".url", entry.auth.URL); err != nil {
			return err
		}
		for _, key := range slices.Sorted(maps.Keys(entry.auth.Params)) {
			if err := validateProxyTemplate(entry.name+".params."+key, entry.auth.Params[key]); err != nil {
				return err
			}
		}
	}
	return validateProxyTemplate("body", string(p.Body))
}

func validateProxyTemplate(field, value string) error {
	// The plugin proxy adds orEmpty to text/template's built-in functions.
	_, err := template.New(field).Funcs(template.FuncMap{
		"orEmpty": func(v any) any { return v },
	}).Parse(value)
	if err != nil {
		return fmt.Errorf("%s: %w", field, err)
	}
	return nil
}
