package testapp

import (
	"encoding/json/v2"
	"fmt"

	"github.com/grafana/grafana-plugin-sdk-go/v3/simple"
	testappv1 "github.com/grafana/grafana-plugin-sdk-go/v3/testapp/pkg/apis/testapp/v1"
	testappv1alpha1 "github.com/grafana/grafana-plugin-sdk-go/v3/testapp/pkg/apis/testapp/v1alpha1"
)

// widgetConverter converts widgets between v1alpha1, whose size is in centimetres, and v1, whose
// size is small, medium or large. Converting to v1 and back keeps a size of the same class, not
// the same number: v1 has no number to keep.
type widgetConverter struct{}

// The v1alpha1 size of each v1 size, and the largest v1alpha1 size of each class.
const (
	smallCentimetres  = 5
	mediumCentimetres = 50
	largeCentimetres  = 500

	smallUpTo  = 10
	mediumUpTo = 100
)

func (widgetConverter) Convert(obj simple.RawKind, targetAPIVersion string) ([]byte, error) {
	if obj.APIVersion == targetAPIVersion {
		return obj.Raw, nil
	}
	switch {
	case obj.APIVersion == testappv1alpha1.GroupVersion.String() && targetAPIVersion == testappv1.GroupVersion.String():
		return toV1(obj.Raw)
	case obj.APIVersion == testappv1.GroupVersion.String() && targetAPIVersion == testappv1alpha1.GroupVersion.String():
		return toV1alpha1(obj.Raw)
	default:
		return nil, fmt.Errorf("cannot convert a widget from %s to %s", obj.APIVersion, targetAPIVersion)
	}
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
