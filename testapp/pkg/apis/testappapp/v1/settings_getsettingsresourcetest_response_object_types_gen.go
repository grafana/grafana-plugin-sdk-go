// Code generated - EDITING IS FUTILE. DO NOT EDIT.

package v1

import (
	"github.com/grafana/grafana-plugin-sdk-go/v3/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
)

// +k8s:openapi-gen=true
type GetSettingsResourceTestResponse struct {
	metav1.TypeMeta             `json:",inline"`
	GetSettingsResourceTestBody `json:",inline"`
}

func NewGetSettingsResourceTestResponse() *GetSettingsResourceTestResponse {
	return &GetSettingsResourceTestResponse{}
}

func (t *GetSettingsResourceTestBody) DeepCopyInto(dst *GetSettingsResourceTestBody) {
	_ = resource.CopyObjectInto(dst, t)
}

func (o *GetSettingsResourceTestResponse) DeepCopyObject() runtime.Object {
	dst := NewGetSettingsResourceTestResponse()
	o.DeepCopyInto(dst)
	return dst
}

func (o *GetSettingsResourceTestResponse) DeepCopyInto(dst *GetSettingsResourceTestResponse) {
	dst.TypeMeta.APIVersion = o.TypeMeta.APIVersion
	dst.TypeMeta.Kind = o.TypeMeta.Kind
	o.GetSettingsResourceTestBody.DeepCopyInto(&dst.GetSettingsResourceTestBody)
}

func (GetSettingsResourceTestResponse) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.testapp.pkg.apis.testappapp.v1.GetSettingsResourceTestResponse"
}

var _ runtime.Object = NewGetSettingsResourceTestResponse()
