// Code generated - EDITING IS FUTILE. DO NOT EDIT.

package v1alpha1

import (
	"github.com/grafana/grafana-plugin-sdk-go/v3/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
)

type GetHelloRequestParamsObject struct {
	metav1.TypeMeta       `json:",inline"`
	GetHelloRequestParams `json:",inline"`
}

func NewGetHelloRequestParamsObject() *GetHelloRequestParamsObject {
	return &GetHelloRequestParamsObject{}
}

func (o *GetHelloRequestParamsObject) DeepCopyObject() runtime.Object {
	dst := NewGetHelloRequestParamsObject()
	o.DeepCopyInto(dst)
	return dst
}

func (o *GetHelloRequestParamsObject) DeepCopyInto(dst *GetHelloRequestParamsObject) {
	dst.TypeMeta.APIVersion = o.TypeMeta.APIVersion
	dst.TypeMeta.Kind = o.TypeMeta.Kind
	_ = resource.CopyObjectInto(&dst.GetHelloRequestParams, &o.GetHelloRequestParams)
}

func (GetHelloRequestParamsObject) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.testapp.pkg.apis.testapp.v1alpha1.GetHelloRequestParamsObject"
}

var _ runtime.Object = NewGetHelloRequestParamsObject()
