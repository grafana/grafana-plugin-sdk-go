// Package partial declares types that cannot be kinds.
package partial

import metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

type NoMeta struct {
	Spec struct{} `json:"spec"`
}

type NoSpec struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata"`
}

type TextSpec string

type HookSpec struct {
	Calls []func() `json:"calls"`
}

type TypoSpec struct {
	Name Strin `json:"name"`
}
