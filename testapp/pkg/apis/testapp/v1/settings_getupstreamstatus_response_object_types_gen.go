// Code generated - EDITING IS FUTILE. DO NOT EDIT.

package v1

import (
	"github.com/grafana/grafana-plugin-sdk-go/v4/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
)

// +k8s:openapi-gen=true
type GetUpstreamStatusResponse struct {
	metav1.TypeMeta       `json:",inline"`
	GetUpstreamStatusBody `json:",inline"`
}

func NewGetUpstreamStatusResponse() *GetUpstreamStatusResponse {
	return &GetUpstreamStatusResponse{}
}

func (t *GetUpstreamStatusBody) DeepCopyInto(dst *GetUpstreamStatusBody) {
	_ = resource.CopyObjectInto(dst, t)
}

func (o *GetUpstreamStatusResponse) DeepCopyObject() runtime.Object {
	dst := NewGetUpstreamStatusResponse()
	o.DeepCopyInto(dst)
	return dst
}

func (o *GetUpstreamStatusResponse) DeepCopyInto(dst *GetUpstreamStatusResponse) {
	dst.TypeMeta.APIVersion = o.TypeMeta.APIVersion
	dst.TypeMeta.Kind = o.TypeMeta.Kind
	o.GetUpstreamStatusBody.DeepCopyInto(&dst.GetUpstreamStatusBody)
}

func (GetUpstreamStatusResponse) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v4.testapp.pkg.apis.testapp.v1.GetUpstreamStatusResponse"
}

var _ runtime.Object = NewGetUpstreamStatusResponse()
