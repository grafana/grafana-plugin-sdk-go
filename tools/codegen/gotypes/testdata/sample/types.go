// Package sample declares kinds in Go.
package sample

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// GadgetKindName uses code that generate has not written yet, so this package does not compile.
var GadgetKindName = GadgetKind().Kind

// Mode is how a gadget runs.
// +enum
type Mode string

const (
	ModeFast Mode = "fast"
	ModeSlow Mode = "slow"
)

type Gadget struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   GadgetSpec   `json:"spec,omitempty"`
	Secure GadgetSecure `json:"secure,omitzero"`
	Status SharedStatus `json:"status,omitempty"`
}

type GadgetList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`

	Items []Gadget `json:"items"`
}

type GadgetSecure struct {
	// Token signs requests.
	Token map[string]string `json:"token,omitzero"`
}

type Embedded struct {
	// Owner is who the gadget belongs to.
	Owner string `json:"owner"`
}

type GadgetSpec struct {
	Embedded `json:",inline"`

	// Title is shown in lists.
	// +k8s:validation:minLength=1
	Title string `json:"title"`
	Mode  Mode   `json:"mode,omitempty"`
	// URL is optional in JSON and has a Go name that does not follow from it.
	URL    *string           `json:"url,omitempty"`
	Parent *Link             `json:"parent,omitempty"`
	Zero   Link              `json:"zero,omitzero"`
	Labels map[string]string `json:"labels,omitempty"`
	// +default=3
	Retries int32 `json:"retries,omitempty"`
	// Any property name is allowed, including a schema keyword.
	Default string `json:"default,omitempty"`
	hidden  string
}

// Link refers to another gadget, and links can nest.
type Link struct {
	ID   int64 `json:"id"`
	Next *Link `json:"next,omitempty"`
}

type SharedStatus struct {
	Updated metav1.Time `json:"updated,omitempty"`
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// NoteSpec has no Note: generate writes the object.
type NoteSpec struct {
	Text string `json:"text"`
}
