//nolint:dupl
package resource

import (
	jsonv1 "encoding/json"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"reflect"
	"strings"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
)

var (
	_ runtime.Object = &TypedObject[any, any]{}
	_ runtime.Object = &TypedSpecObject[any]{}
	_ runtime.Object = &TypedSpecStatusObject[any, any]{}
)

// TypedSpecObject holds a typed spec without status or other subresource fields.
type TypedSpecObject[T any] struct {
	metav1.TypeMeta   `  json:",inline"`
	metav1.ObjectMeta `  json:"metadata"`
	Spec              T `json:"spec"`

	Secure InlineSecureValues `json:"secure,omitempty"`
}

func (t *TypedSpecObject[T]) GetSpec() any {
	return t.Spec
}

func (t *TypedSpecObject[T]) SetSpec(spec any) error {
	cast, ok := spec.(T)
	if !ok {
		return errors.New("spec must be of type map[string]any")
	}
	t.Spec = cast
	return nil
}

// DeepCopyObject creates a copy of the object. It uses JSON marshaling for copying the spec data.
// nolint:revive,staticcheck
func (t *TypedSpecObject[T]) DeepCopyObject() runtime.Object {
	cpy := &TypedSpecObject[T]{}
	cpy.APIVersion = t.APIVersion
	cpy.Kind = t.Kind
	cpy.ObjectMeta = *t.ObjectMeta.DeepCopy()
	cpy.Secure = CopySecureValues(t.Secure)
	// Copying spec is just json marshal/unmarshal--it's a bit slower, but less complicated for now
	// Efficient implementations of Copy()/DeepCopyObject() should be bespoke in implementations of Object
	specBytes, err := json.Marshal(t.Spec, jsonv1.DefaultOptionsV1())
	if err != nil {
		// We really shouldn't end up here, but we don't want to panic. So we actually do nothing
	} else if err := json.Unmarshal(specBytes, &cpy.Spec, jsonv1.DefaultOptionsV1()); err != nil {
		// Again, we shouldn't be hitting here with normal data, but we don't want to panic
	}
	return cpy
}

// TypedSpecStatusObject is an implementation of Object which has a typed Spec and Status subresource.
// Other subresources are not encapsulated by this object implementation.
type TypedSpecStatusObject[Spec, Status any] struct {
	Secure            InlineSecureValues `json:"secure,omitempty" yaml:"secure,omitempty"`
	metav1.TypeMeta   `       json:",inline"`
	metav1.ObjectMeta `       json:"metadata"`
	Spec              Spec   `json:"spec"`
	Status            Status `json:"status"`
}

func (t *TypedSpecStatusObject[T, S]) GetSpec() any {
	return t.Spec
}

func (t *TypedSpecStatusObject[T, S]) SetSpec(spec any) error {
	cast, ok := spec.(T)
	if !ok {
		return errors.New("spec must be of type map[string]any")
	}
	t.Spec = cast
	return nil
}

// DeepCopyObject creates a copy of the object, using JSON marshaling to copy the spec and status objects.
// nolint:revive,staticcheck
func (t *TypedSpecStatusObject[T, S]) DeepCopyObject() runtime.Object {
	cpy := &TypedSpecStatusObject[T, S]{}
	cpy.APIVersion = t.APIVersion
	cpy.Kind = t.Kind
	cpy.ObjectMeta = *t.ObjectMeta.DeepCopy()
	cpy.Secure = CopySecureValues(t.Secure)
	// Copying spec is just json marshal/unmarshal--it's a bit slower, but less complicated for now
	// Efficient implementations of Copy()/DeepCopyObject() should be bespoke in implementations of Object
	specBytes, err := json.Marshal(t.Spec, jsonv1.DefaultOptionsV1())
	if err != nil {
		// We really shouldn't end up here, but we don't want to panic. So we actually do nothing
	} else if err := json.Unmarshal(specBytes, &cpy.Spec, jsonv1.DefaultOptionsV1()); err != nil {
		// Again, we shouldn't be hitting here with normal data, but we don't want to panic
	}
	statusBytes, err := json.Marshal(t.Status, jsonv1.DefaultOptionsV1())
	if err != nil {
		// We really shouldn't end up here, but we don't want to panic. So we actually do nothing
	} else if err := json.Unmarshal(statusBytes, &cpy.Status, jsonv1.DefaultOptionsV1()); err != nil {
		// Again, we shouldn't be hitting here with normal data, but we don't want to panic
	}
	return cpy
}

// TypedObject is an implementation of Object which has a typed Spec, and an arbitrary set of typed subresources
// governed by top-level exported fields of the SubresourceCatalog type.
// It is generally more efficient to use a bespoke Object implementation, or TypedSpecObject or TypedSpecStatusObject,
// as this type uses reflection for JSON encoding and status access.
type TypedObject[Spec, SubresourceCatalog any] struct {
	Secure            InlineSecureValues `json:"secure,omitempty" yaml:"secure,omitempty"`
	metav1.TypeMeta   `                   json:",inline"`
	metav1.ObjectMeta `                   json:"metadata"`
	Spec              Spec               `json:"spec"`
	Subresources      SubresourceCatalog `json:"-"`
}

func (t *TypedObject[Spec, Sub]) GetSpec() any {
	return t.Spec
}

func (t *TypedObject[Spec, Sub]) SetSpec(spec any) error {
	cast, ok := spec.(Spec)
	if !ok {
		return errors.New("provided spec not convertible to Spec type")
	}
	t.Spec = cast
	return nil
}

// DeepCopyObject creates a copy of the object, using JSON marshaling to copy the spec and status objects.
// nolint:revive,staticcheck
func (t *TypedObject[Spec, Sub]) DeepCopyObject() runtime.Object {
	cpy := &TypedObject[Spec, Sub]{}
	cpy.APIVersion = t.APIVersion
	cpy.Kind = t.Kind
	cpy.ObjectMeta = *t.ObjectMeta.DeepCopy()
	cpy.Secure = CopySecureValues(t.Secure)
	// Copying spec is just json marshal/unmarshal--it's a bit slower, but less complicated for now
	// Efficient implementations of Copy()/DeepCopyObject() should be bespoke in implementations of Object
	specBytes, err := json.Marshal(t.Spec, jsonv1.DefaultOptionsV1())
	if err != nil {
		// We really shouldn't end up here, but we don't want to panic. So we actually do nothing
	} else if err := json.Unmarshal(specBytes, &cpy.Spec, jsonv1.DefaultOptionsV1()); err != nil {
		// Again, we shouldn't be hitting here with normal data, but we don't want to panic
	}
	srBytes, err := json.Marshal(t.Spec, jsonv1.DefaultOptionsV1())
	if err != nil {
		// We really shouldn't end up here, but we don't want to panic. So we actually do nothing
	} else if err := json.Unmarshal(srBytes, &cpy.Subresources, jsonv1.DefaultOptionsV1()); err != nil {
		// Again, we shouldn't be hitting here with normal data, but we don't want to panic
	}
	return cpy
}

// MarshalJSONTo writes the object as Kubernetes-style JSON. It encodes with enc's options,
// so WriteJSON can write secure values in plaintext.
func (t *TypedObject[Spec, Sub]) MarshalJSONTo(enc *jsontext.Encoder) error {
	m := make(map[string]any)
	m["kind"] = t.Kind
	m["apiVersion"] = t.APIVersion
	m["metadata"] = t.ObjectMeta
	m["spec"] = t.Spec
	v := reflect.ValueOf(t.Subresources)
	for v.Kind() == reflect.Pointer || v.Kind() == reflect.Interface {
		v = v.Elem()
	}
	typ := v.Type()
	for i := 0; i < v.NumField(); i++ {
		fn := typ.Field(i).Name
		js := typ.Field(i).Tag.Get("json")
		if js != "" {
			jsv := strings.Split(js, ",")
			fn = jsv[0]
			if len(jsv) > 1 && jsv[1] == "omitempty" {
				continue
			}
		}
		m[fn] = v.Field(i).Interface()
	}
	if len(t.Secure) > 0 {
		m["secure"] = t.Secure
	}
	return json.MarshalEncode(enc, m, jsonv1.DefaultOptionsV1())
}

func (t *TypedObject[Spec, Sub]) UnmarshalJSON(data []byte) error {
	m := make(map[string]jsonv1.RawMessage)
	err := json.Unmarshal(data, &m, jsonv1.DefaultOptionsV1())
	if err != nil {
		return err
	}
	if err = json.Unmarshal(m["apiVersion"], &t.APIVersion, jsonv1.DefaultOptionsV1()); err != nil {
		return fmt.Errorf("error reading apiVersion: %w", err)
	}
	if err = json.Unmarshal(m["kind"], &t.Kind, jsonv1.DefaultOptionsV1()); err != nil {
		return fmt.Errorf("error reading kind: %w", err)
	}
	if err = json.Unmarshal(m["metadata"], &t.ObjectMeta, jsonv1.DefaultOptionsV1()); err != nil {
		return fmt.Errorf("error reading metadata: %w", err)
	}
	if err = json.Unmarshal(m["spec"], &t.Spec, jsonv1.DefaultOptionsV1()); err != nil {
		return fmt.Errorf("error reading spec: %w", err)
	}
	t.Secure = nil
	if raw, ok := m["secure"]; ok {
		if err := json.Unmarshal(raw, &t.Secure, jsonv1.DefaultOptionsV1()); err != nil {
			return err
		}
	}
	return json.Unmarshal(data, &t.Subresources, jsonv1.DefaultOptionsV1())
}

func (t *TypedSpecObject[T]) GetSecureValues() InlineSecureValues { return t.Secure }
func (t *TypedSpecObject[T]) SetSecureValues(values InlineSecureValues) error {
	t.Secure = values
	return nil
}

func (t *TypedSpecStatusObject[T, S]) GetSecureValues() InlineSecureValues { return t.Secure }
func (t *TypedSpecStatusObject[T, S]) SetSecureValues(values InlineSecureValues) error {
	t.Secure = values
	return nil
}

func (t *TypedObject[Spec, Sub]) GetSecureValues() InlineSecureValues { return t.Secure }
func (t *TypedObject[Spec, Sub]) SetSecureValues(values InlineSecureValues) error {
	t.Secure = values
	return nil
}

// statusContainer exposes the catalog only to the package's status accessor.
func (t *TypedObject[Spec, Sub]) statusContainer() reflect.Value {
	return reflect.ValueOf(&t.Subresources).Elem()
}
