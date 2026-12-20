package v1alpha1

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"reflect"
	"strings"
)

// UnmarshalJSONFrom requires an explicit boolean in the wire format.
// CUE supplies the default before emitting JSON.
func (k *KindDefinition) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	type plain KindDefinition
	var value struct {
		plain
		Namespaced *bool          `json:"namespaced"`
		Scope      jsontext.Value `json:"scope"`
	}
	if err := json.UnmarshalDecode(dec, &value); err != nil {
		return err
	}
	if len(value.Scope) > 0 {
		return errors.New("kind.scope is not supported; use namespaced")
	}
	if value.Namespaced == nil {
		return errors.New("kind.namespaced must be a boolean")
	}
	*k = KindDefinition(value.plain)
	k.Namespaced = *value.Namespaced
	return nil
}

// UnmarshalJSONFrom rejects obsolete selectors that could turn a pair into a default.
func (r *ObjectConversion) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	type plain ObjectConversion
	return json.UnmarshalDecode(dec, (*plain)(r), json.RejectUnknownMembers(true))
}

// UnmarshalJSONFrom rejects shared fields misplaced on version entries.
func (k *ManifestVersionKind) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	type plain ManifestVersionKind
	return json.UnmarshalDecode(dec, (*plain)(k), json.RejectUnknownMembers(true))
}

// UnmarshalJSONFrom reads older version arrays and promotes their shared fields.
// New manifests use name-keyed maps at both levels.
func (s *Spec) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	type plain Spec
	type shared KindDefinition
	type versioned ManifestVersionKind
	var value plain
	var definitions map[string]KindDefinition
	legacy := json.UnmarshalFromFunc(func(d *jsontext.Decoder, kinds *map[string]ManifestVersionKind) error {
		if d.PeekKind() != '[' {
			return errors.ErrUnsupported
		}
		var entries []struct {
			Kind       string         `json:"kind"`
			Scope      jsontext.Value `json:"scope"`
			Namespaced *bool          `json:"namespaced"`
			shared
			versioned
		}
		if err := json.UnmarshalDecode(d, &entries); err != nil {
			return err
		}
		*kinds = make(map[string]ManifestVersionKind, len(entries))
		for _, entry := range entries {
			name := entry.Kind
			if _, ok := (*kinds)[name]; ok || name == "" {
				return fmt.Errorf("invalid or duplicate kind %q", name)
			}
			if len(entry.Scope) > 0 {
				return errors.New("kind.scope is not supported; use namespaced")
			}
			if entry.Namespaced == nil {
				return errors.New("kind.namespaced must be a boolean")
			}
			def := KindDefinition(entry.shared)
			def.Namespaced = *entry.Namespaced
			if def.Plural == "" {
				def.Plural = name + "s"
			}
			if def.Resource == "" {
				def.Resource = strings.ToLower(def.Plural)
			}
			if definitions == nil {
				definitions = map[string]KindDefinition{}
			}
			if prev, ok := definitions[name]; ok && !reflect.DeepEqual(prev, def) {
				return fmt.Errorf("kind %s shared properties differ across versions", name)
			}
			definitions[name] = def
			(*kinds)[name] = ManifestVersionKind(entry.versioned)
		}
		return nil
	})
	existing, _ := json.GetOption(dec.Options(), json.WithUnmarshalers)
	if err := json.UnmarshalDecode(dec, &value, json.WithUnmarshalers(json.JoinUnmarshalers(legacy, existing))); err != nil {
		return err
	}
	if definitions != nil {
		if value.Kinds != nil {
			return errors.New("cannot mix version kind arrays with shared kind definitions")
		}
		value.Kinds = definitions
	}
	*s = Spec(value)
	return nil
}
