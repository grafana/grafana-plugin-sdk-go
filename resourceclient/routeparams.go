package resourceclient

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"net/url"
	"strings"
)

// QueryValues encodes a route's query parameters, such as the generated <Route>RequestParams, as
// URL query values. Each field is named by its JSON name. A nil or absent field is left out, an
// array adds one value per element, and an object is an error. Generated route clients call it.
func QueryValues(params any) (url.Values, error) {
	raw, err := json.Marshal(params)
	if err != nil {
		return nil, fmt.Errorf("query parameters: %w", err)
	}
	var fields map[string]jsontext.Value
	if err := json.Unmarshal(raw, &fields); err != nil {
		return nil, fmt.Errorf("query parameters must be an object: %w", err)
	}
	values := url.Values{}
	for name, value := range fields {
		if value.Kind() == '[' {
			var items []jsontext.Value
			if err := json.Unmarshal(value, &items); err != nil {
				return nil, fmt.Errorf("query parameter %q: %w", name, err)
			}
			for _, item := range items {
				if err := addQueryValue(values, name, item); err != nil {
					return nil, err
				}
			}
			continue
		}
		if err := addQueryValue(values, name, value); err != nil {
			return nil, err
		}
	}
	return values, nil
}

func addQueryValue(values url.Values, name string, value jsontext.Value) error {
	switch value.Kind() {
	case 'n':
		return nil
	case '"':
		var s string
		if err := json.Unmarshal(value, &s); err != nil {
			return fmt.Errorf("query parameter %q: %w", name, err)
		}
		values.Add(name, s)
	case '0', 't', 'f':
		values.Add(name, string(value))
	default:
		return fmt.Errorf("query parameter %q is a %v, which a query cannot carry", name, value.Kind())
	}
	return nil
}

// expandRoutePath fills the parameters of a route path, such as {file}, from params. A parameter
// that matches the rest of the path ({path...}, {path:*}, or {path} as the last segment) may hold
// slashes; any other must be one non-empty segment. Every parameter needs a value, and every value
// a parameter.
func expandRoutePath(path string, params map[string]string) (string, error) {
	segments := strings.Split(strings.Trim(path, "/"), "/")
	used := make(map[string]bool, len(params))
	expanded := make([]string, 0, len(segments))
	for i, segment := range segments {
		name, ok := strings.CutPrefix(segment, "{")
		if !ok {
			expanded = append(expanded, segment)
			continue
		}
		name, ok = strings.CutSuffix(name, "}")
		if !ok {
			return "", fmt.Errorf("route path %q: a parameter must be a whole path segment: %s", path, segment)
		}
		rest := false
		if n, cut := strings.CutSuffix(name, "..."); cut {
			name, rest = n, true
		} else if n, cut := strings.CutSuffix(name, ":*"); cut {
			name, rest = n, true
		} else if name == "path" && i == len(segments)-1 {
			rest = true
		}
		value, ok := params[name]
		if !ok || value == "" {
			return "", fmt.Errorf("route path %q: path parameter %q needs a value", path, name)
		}
		if !rest && strings.Contains(value, "/") {
			return "", fmt.Errorf("route path %q: path parameter %q is one segment and cannot hold a slash", path, name)
		}
		used[name] = true
		expanded = append(expanded, strings.Trim(value, "/"))
	}
	for name := range params {
		if !used[name] {
			return "", fmt.Errorf("route path %q has no parameter %q", path, name)
		}
	}
	return strings.Join(expanded, "/"), nil
}
