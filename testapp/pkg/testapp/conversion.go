package testapp

import (
	"encoding/json/v2"
	"fmt"

	"context"
	"github.com/grafana/grafana-plugin-sdk-go/v3/genproto/v3/plugin"
	testappv1 "github.com/grafana/grafana-plugin-sdk-go/v3/testapp/pkg/apis/testappapp/v1"
	testappv1alpha1 "github.com/grafana/grafana-plugin-sdk-go/v3/testapp/pkg/apis/testappapp/v1alpha1"
)

// Conversion converts widgets between v1alpha1, whose size is in centimetres, and v1, whose
// size is small, medium or large. Converting to v1 and back keeps a size of the same class, not
// the same number: v1 has no number to keep.

// The v1alpha1 size of each v1 size, and the largest v1alpha1 size of each class.
const (
	smallCentimetres  = 5
	mediumCentimetres = 50
	largeCentimetres  = 500

	smallUpTo  = 10
	mediumUpTo = 100
)

func (*handlers) ConvertObjects(_ context.Context, req *pluginproto.ConvertObjectsRequest) (*pluginproto.ConvertObjectsResponse, error) {
	res := pluginproto.ConvertObjectsResponse_builder{Uid: new(req.GetUid())}.Build()
	target := req.GetTarget()
	var converted []*pluginproto.ConvertObjectsResponse_Object
	for _, raw := range req.GetObjects() {
		var meta struct {
			APIVersion string `json:"apiVersion"`
			Kind       string `json:"kind"`
		}
		err := json.Unmarshal(raw, &meta)
		var out []byte
		if err == nil {
			switch {
			case target.GetGroup() != testappv1.APIGroup || target.GetKind() != "Widget" || meta.Kind != "Widget":
				err = fmt.Errorf("unsupported conversion kind")
			case meta.APIVersion == target.GetGroup()+"/"+target.GetVersion():
				out = raw
			case meta.APIVersion == testappv1alpha1.GroupVersion.String() && target.GetVersion() == testappv1.APIVersion:
				out, err = toV1(raw)
			case meta.APIVersion == testappv1.GroupVersion.String() && target.GetVersion() == testappv1alpha1.APIVersion:
				out, err = toV1alpha1(raw)
			default:
				err = fmt.Errorf("cannot convert a widget from %s to %s", meta.APIVersion, target.GetVersion())
			}
		}
		if err != nil {
			res.SetError(pluginproto.StatusResult_builder{Status: new("Failure"), Message: new(err.Error())}.Build())
			return res, nil
		}
		converted = append(converted, pluginproto.ConvertObjectsResponse_Object_builder{Raw: out}.Build())
	}
	res.SetConverted(converted)
	return res, nil
}

func toV1(raw []byte) ([]byte, error) {
	var src testappv1alpha1.Widget
	if err := json.Unmarshal(raw, &src); err != nil {
		return nil, err
	}
	dst := testappv1.Widget{
		TypeMeta:   src.TypeMeta,
		ObjectMeta: src.ObjectMeta,
		Spec:       testappv1.WidgetSpec{Title: src.Spec.Title, Size: testappv1.WidgetSpecSizeLarge},
	}
	switch {
	case src.Spec.Size <= smallUpTo:
		dst.Spec.Size = testappv1.WidgetSpecSizeSmall
	case src.Spec.Size <= mediumUpTo:
		dst.Spec.Size = testappv1.WidgetSpecSizeMedium
	}
	dst.APIVersion = testappv1.GroupVersion.String()
	return json.Marshal(dst)
}

func toV1alpha1(raw []byte) ([]byte, error) {
	var src testappv1.Widget
	if err := json.Unmarshal(raw, &src); err != nil {
		return nil, err
	}
	dst := testappv1alpha1.Widget{
		TypeMeta:   src.TypeMeta,
		ObjectMeta: src.ObjectMeta,
		Spec:       testappv1alpha1.WidgetSpec{Title: src.Spec.Title, Size: largeCentimetres},
	}
	switch src.Spec.Size {
	case testappv1.WidgetSpecSizeSmall:
		dst.Spec.Size = smallCentimetres
	case testappv1.WidgetSpecSizeMedium:
		dst.Spec.Size = mediumCentimetres
	}
	dst.APIVersion = testappv1alpha1.GroupVersion.String()
	return json.Marshal(dst)
}
