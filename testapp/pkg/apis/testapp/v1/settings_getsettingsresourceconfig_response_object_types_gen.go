// Code generated - EDITING IS FUTILE. DO NOT EDIT.

package v1

import (
	"github.com/grafana/grafana-plugin-sdk-go/v4/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
)

// +k8s:openapi-gen=true
type GetSettingsResourceConfigResponse struct {
	metav1.TypeMeta               `json:",inline"`
	GetSettingsResourceConfigBody `json:",inline"`
}

func NewGetSettingsResourceConfigResponse() *GetSettingsResourceConfigResponse {
	return &GetSettingsResourceConfigResponse{}
}

func (t *GetSettingsResourceConfigBody) DeepCopyInto(dst *GetSettingsResourceConfigBody) {
	_ = resource.CopyObjectInto(dst, t)
}

func (o *GetSettingsResourceConfigResponse) DeepCopyObject() runtime.Object {
	dst := NewGetSettingsResourceConfigResponse()
	o.DeepCopyInto(dst)
	return dst
}

func (o *GetSettingsResourceConfigResponse) DeepCopyInto(dst *GetSettingsResourceConfigResponse) {
	dst.TypeMeta.APIVersion = o.TypeMeta.APIVersion
	dst.TypeMeta.Kind = o.TypeMeta.Kind
	o.GetSettingsResourceConfigBody.DeepCopyInto(&dst.GetSettingsResourceConfigBody)
}

func (GetSettingsResourceConfigResponse) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v4.testapp.pkg.apis.testapp.v1.GetSettingsResourceConfigResponse"
}

var _ runtime.Object = NewGetSettingsResourceConfigResponse()
