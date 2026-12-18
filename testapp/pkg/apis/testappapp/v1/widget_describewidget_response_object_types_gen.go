// Code generated - EDITING IS FUTILE. DO NOT EDIT.

package v1

import (
	"github.com/grafana/grafana-plugin-sdk-go/v3/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
)

// +k8s:openapi-gen=true
type DescribeWidgetResponse struct {
	metav1.TypeMeta    `json:",inline"`
	DescribeWidgetBody `json:",inline"`
}

func NewDescribeWidgetResponse() *DescribeWidgetResponse {
	return &DescribeWidgetResponse{}
}

func (t *DescribeWidgetBody) DeepCopyInto(dst *DescribeWidgetBody) {
	_ = resource.CopyObjectInto(dst, t)
}

func (o *DescribeWidgetResponse) DeepCopyObject() runtime.Object {
	dst := NewDescribeWidgetResponse()
	o.DeepCopyInto(dst)
	return dst
}

func (o *DescribeWidgetResponse) DeepCopyInto(dst *DescribeWidgetResponse) {
	dst.TypeMeta.APIVersion = o.TypeMeta.APIVersion
	dst.TypeMeta.Kind = o.TypeMeta.Kind
	o.DescribeWidgetBody.DeepCopyInto(&dst.DescribeWidgetBody)
}

func (DescribeWidgetResponse) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.testapp.pkg.apis.testappapp.v1.DescribeWidgetResponse"
}

var _ runtime.Object = NewDescribeWidgetResponse()
