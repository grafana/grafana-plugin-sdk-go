// Code generated - EDITING IS FUTILE. DO NOT EDIT.

package v1alpha1

import (
	"github.com/grafana/grafana-plugin-sdk-go/v3/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
)

// +k8s:openapi-gen=true
type EchoResponse struct {
	metav1.TypeMeta `json:",inline"`
	EchoBody        `json:",inline"`
}

func NewEchoResponse() *EchoResponse {
	return &EchoResponse{}
}

func (t *EchoBody) DeepCopyInto(dst *EchoBody) {
	_ = resource.CopyObjectInto(dst, t)
}

func (o *EchoResponse) DeepCopyObject() runtime.Object {
	dst := NewEchoResponse()
	o.DeepCopyInto(dst)
	return dst
}

func (o *EchoResponse) DeepCopyInto(dst *EchoResponse) {
	dst.TypeMeta.APIVersion = o.TypeMeta.APIVersion
	dst.TypeMeta.Kind = o.TypeMeta.Kind
	o.EchoBody.DeepCopyInto(&dst.EchoBody)
}

func (EchoResponse) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.testapp.pkg.apis.testapp.v1alpha1.EchoResponse"
}

var _ runtime.Object = NewEchoResponse()
