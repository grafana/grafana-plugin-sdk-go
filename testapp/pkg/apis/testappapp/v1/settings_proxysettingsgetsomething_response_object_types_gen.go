// Code generated - EDITING IS FUTILE. DO NOT EDIT.

package v1

import (
	"github.com/grafana/grafana-plugin-sdk-go/v3/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
)

// +k8s:openapi-gen=true
type ProxySettingsGetSomethingResponse struct {
	metav1.TypeMeta               `json:",inline"`
	ProxySettingsGetSomethingBody `json:",inline"`
}

func NewProxySettingsGetSomethingResponse() *ProxySettingsGetSomethingResponse {
	return &ProxySettingsGetSomethingResponse{}
}

func (t *ProxySettingsGetSomethingBody) DeepCopyInto(dst *ProxySettingsGetSomethingBody) {
	_ = resource.CopyObjectInto(dst, t)
}

func (o *ProxySettingsGetSomethingResponse) DeepCopyObject() runtime.Object {
	dst := NewProxySettingsGetSomethingResponse()
	o.DeepCopyInto(dst)
	return dst
}

func (o *ProxySettingsGetSomethingResponse) DeepCopyInto(dst *ProxySettingsGetSomethingResponse) {
	dst.TypeMeta.APIVersion = o.TypeMeta.APIVersion
	dst.TypeMeta.Kind = o.TypeMeta.Kind
	o.ProxySettingsGetSomethingBody.DeepCopyInto(&dst.ProxySettingsGetSomethingBody)
}

func (ProxySettingsGetSomethingResponse) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.testapp.pkg.apis.testappapp.v1.ProxySettingsGetSomethingResponse"
}

var _ runtime.Object = NewProxySettingsGetSomethingResponse()
