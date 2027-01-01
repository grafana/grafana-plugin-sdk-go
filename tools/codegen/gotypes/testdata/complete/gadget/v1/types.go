package v1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/grafana/grafana-plugin-sdk-go/v3/resource"
)

// Gadget declares its object and list.
type Gadget struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   GadgetSpec   `json:"spec,omitempty"`
	Secure GadgetSecure `json:"secure,omitzero"`
}

type GadgetList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`

	Items []Gadget `json:"items"`
}

type GadgetSecure struct {
	Token resource.InlineSecureValue `json:"token,omitzero"`
}

type GadgetSpec struct {
	Title  string            `json:"title"`
	Parent *Link             `json:"parent,omitempty"`
	Zero   Link              `json:"zero,omitzero"`
	Labels map[string]string `json:"labels,omitempty"`
	hidden []string
}

// Link has a model name and a copy of its own.
type Link struct {
	IDs []int64 `json:"ids"`
}

func (Link) OpenAPIModelName() string { return "custom.Link" }

func (l *Link) DeepCopy() *Link { return &Link{IDs: append([]int64{42}, l.IDs...)} }

// NoteSpec has no Note: generate writes the object and its list.
type NoteSpec struct {
	Tags []string `json:"tags"`
}

type NoteStatus struct {
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// LooseSpec has a field that deepcopy-gen cannot copy.
type LooseSpec struct {
	Values map[string]any `json:"values,omitempty"`
}

// FindOptions belongs to no kind.
type FindOptions struct {
	Names []string `json:"names,omitempty"`
}

// Internal is left out.
// +k8s:deepcopy-gen=false
// +k8s:openapi-gen=false
type Internal struct {
	Names []string
}
