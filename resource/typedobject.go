//nolint:dupl
package resource

import (
	jsonv1 "encoding/json"
	"encoding/json/v2"
	"errors"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
)

var (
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
