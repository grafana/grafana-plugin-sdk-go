package resource

import (
	jsonv1 "encoding/json"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
)

var (
	_ runtime.Object = &UntypedObject{}
	_ ListObject     = &UntypedList{}
)

// UntypedObject implements Object and represents a generic implementation of an instance of any kubernetes Kind.
type UntypedObject struct {
	metav1.TypeMeta
	metav1.ObjectMeta `json:"metadata"`
	// Spec is an untyped map representing the spec data
	Spec map[string]any `json:"spec"`
	// Subresources contains all subresources in raw JSON bytes
	Subresources map[string]jsonv1.RawMessage
	// Optional secure values
	Secure InlineSecureValues `json:"secure,omitempty" yaml:"secure,omitempty"`
}

func (u *UntypedObject) GetSpec() any {
	return u.Spec
}

func (u *UntypedObject) SetSpec(spec any) error {
	cast, ok := spec.(map[string]any)
	if !ok {
		return errors.New("spec must be of type map[string]any")
	}
	u.Spec = cast
	return nil
}

func (u *UntypedObject) GetSubresource(key string) (any, bool) {
	if sr, ok := u.Subresources[key]; ok {
		return sr, true
	}
	return nil, false
}

func (u *UntypedObject) SetSubresource(key string, val any) error {
	cast, ok := val.(jsonv1.RawMessage)
	if !ok {
		if check, ok := val.([]byte); ok {
			cast = check
		} else {
			var err error
			cast, err = json.Marshal(val, jsonv1.DefaultOptionsV1())
			if err != nil {
				return err
			}
		}
	}
	if u.Subresources == nil {
		u.Subresources = make(map[string]jsonv1.RawMessage)
	}
	u.Subresources[key] = cast
	return nil
}

func (u *UntypedObject) UnmarshalJSON(data []byte) error {
	m := make(map[string]jsonv1.RawMessage)
	err := json.Unmarshal(data, &m, jsonv1.DefaultOptionsV1())
	if err != nil {
		return err
	}
	if err = json.Unmarshal(m["apiVersion"], &u.APIVersion, jsonv1.DefaultOptionsV1()); err != nil {
		return fmt.Errorf("error reading apiVersion: %w", err)
	}
	if err = json.Unmarshal(m["kind"], &u.Kind, jsonv1.DefaultOptionsV1()); err != nil {
		return fmt.Errorf("error reading kind: %w", err)
	}
	if err = json.Unmarshal(m["metadata"], &u.ObjectMeta, jsonv1.DefaultOptionsV1()); err != nil {
		return fmt.Errorf("error reading metadata: %w", err)
	}
	u.Secure = nil
	for k, v := range m {
		if k == "secure" {
			if err := json.Unmarshal(v, &u.Secure, jsonv1.DefaultOptionsV1()); err != nil {
				return err
			}
			continue
		}
		if k == "apiVersion" || k == "kind" || k == "metadata" {
			continue
		}
		if k == "spec" {
			u.Spec = make(map[string]any)
			if err = json.Unmarshal(v, &u.Spec, jsonv1.DefaultOptionsV1()); err != nil {
				return err
			}
			continue
		}
		if u.Subresources == nil {
			u.Subresources = make(map[string]jsonv1.RawMessage)
		}
		u.Subresources[k] = v
	}
	return nil
}

// MarshalJSONTo writes the object as Kubernetes-style JSON. It encodes with enc's options,
// so WriteJSON can write secure values in plaintext.
func (u *UntypedObject) MarshalJSONTo(enc *jsontext.Encoder) error {
	m := make(map[string]any)
	m["kind"] = u.Kind
	m["apiVersion"] = u.APIVersion
	m["metadata"] = u.ObjectMeta
	m["spec"] = u.Spec
	for k, v := range u.Subresources {
		m[k] = v
	}
	if len(u.Secure) > 0 {
		m["secure"] = u.Secure
	}
	return json.MarshalEncode(enc, m, jsonv1.DefaultOptionsV1())
}

// DeepCopyObject creates a copy of the object, using JSON marshaling to copy the spec,
// and slice copy for the subresource bytes
// nolint:revive,staticcheck
func (u *UntypedObject) DeepCopyObject() runtime.Object {
	cpy := &UntypedObject{}
	cpy.APIVersion = u.APIVersion
	cpy.Kind = u.Kind
	cpy.ObjectMeta = *u.ObjectMeta.DeepCopy()
	cpy.Secure = CopySecureValues(u.Secure)
	cpy.Spec = make(map[string]any)
	// Copying spec is just json marshal/unmarshal--it's a bit slower, but less complicated for now
	// Efficient implementations of Copy()/DeepCopyObject() should be bespoke in implementations of Object2
	if len(u.Spec) > 0 {
		specBytes, err := json.Marshal(u.Spec, jsonv1.DefaultOptionsV1())
		if err != nil {
			// We really shouldn't end up here, but we don't want to panic. So we actually do nothing
		} else if err := json.Unmarshal(specBytes, &cpy.Spec, jsonv1.DefaultOptionsV1()); err != nil {
			// Again, we shouldn't be hitting here with normal data, but we don't want to panic
		}
	}
	cpy.Subresources = make(map[string]jsonv1.RawMessage)
	for k, v := range u.Subresources {
		srCopy := make([]byte, len(v))
		copy(srCopy, v)
		cpy.Subresources[k] = srCopy
	}
	return cpy
}

type UntypedList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata"`
	Items           []runtime.Object `json:"items"`
}

func (u *UntypedList) DeepCopyObject() runtime.Object {
	cpy := &UntypedList{
		TypeMeta: u.TypeMeta,
		Items:    make([]runtime.Object, len(u.Items)),
	}
	u.DeepCopyInto(&cpy.ListMeta)
	for i := 0; i < len(u.Items); i++ {
		cpy.Items[i] = u.Items[i].DeepCopyObject()
	}
	return cpy
}

func (u *UntypedList) GetItems() []runtime.Object {
	return u.Items
}

func (u *UntypedList) SetItems(items []runtime.Object) {
	u.Items = items
}

func (u *UntypedObject) GetSecureValues() InlineSecureValues { return u.Secure }
func (u *UntypedObject) SetSecureValues(values InlineSecureValues) error {
	u.Secure = values
	return nil
}
