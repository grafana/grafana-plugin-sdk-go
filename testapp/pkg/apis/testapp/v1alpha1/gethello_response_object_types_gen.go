// Code generated - EDITING IS FUTILE. DO NOT EDIT.

package v1alpha1

import (
	"github.com/grafana/grafana-plugin-sdk-go/v3/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
)

// +k8s:openapi-gen=true
type GetHelloResponse struct {
	metav1.TypeMeta `json:",inline"`
	GetHelloBody    `json:",inline"`
}

func NewGetHelloResponse() *GetHelloResponse {
	return &GetHelloResponse{}
}

func (t *GetHelloBody) DeepCopyInto(dst *GetHelloBody) {
	_ = resource.CopyObjectInto(dst, t)
}

func (o *GetHelloResponse) DeepCopyObject() runtime.Object {
	dst := NewGetHelloResponse()
	o.DeepCopyInto(dst)
	return dst
}

func (o *GetHelloResponse) DeepCopyInto(dst *GetHelloResponse) {
	dst.TypeMeta.APIVersion = o.TypeMeta.APIVersion
	dst.TypeMeta.Kind = o.TypeMeta.Kind
	o.GetHelloBody.DeepCopyInto(&dst.GetHelloBody)
}

func (GetHelloResponse) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.testapp.pkg.apis.testapp.v1alpha1.GetHelloResponse"
}

var _ runtime.Object = NewGetHelloResponse()
