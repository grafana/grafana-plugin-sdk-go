package testapp

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"encoding/json/v2"
	"github.com/grafana/grafana-plugin-sdk-go/v3/genproto/v3/plugin"
	testappv1 "github.com/grafana/grafana-plugin-sdk-go/v3/testapp/pkg/apis/testapp/v1"
)

const (
	// maxTags is the most tags a widget may have.
	maxTags = 5
	// sizeLabel is the label the mutator sets to a widget's size, so widgets can be listed by size.
	sizeLabel = "testapp.ext.grafana.app/size"
)

// AdmissionReview mutates v1 widgets before validating them.
func (*handlers) AdmissionReview(_ context.Context, req *pluginproto.AdmissionReviewRequest) (*pluginproto.AdmissionReviewResponse, error) {
	kind := req.GetKind()
	if kind.GetGroup() != testappv1.APIGroup || kind.GetVersion() != testappv1.APIVersion || kind.GetKind() != "Widget" {
		return deny("unsupported widget kind", http.StatusBadRequest), nil
	}
	if req.GetOperation() == pluginproto.AdmissionReviewRequest_OPERATION_DELETE {
		return pluginproto.AdmissionReviewResponse_builder{Allowed: new(true)}.Build(), nil
	}
	if req.GetOperation() != pluginproto.AdmissionReviewRequest_OPERATION_CREATE && req.GetOperation() != pluginproto.AdmissionReviewRequest_OPERATION_UPDATE {
		return deny("unsupported admission operation", http.StatusBadRequest), nil
	}
	var widget testappv1.Widget
	if err := json.Unmarshal(req.GetObjectBytes(), &widget); err != nil {
		return deny(err.Error(), http.StatusBadRequest), nil
	}
	widget.Spec.Title = strings.TrimSpace(widget.Spec.Title)
	slices.Sort(widget.Spec.Tags)
	widget.Spec.Tags = slices.Compact(widget.Spec.Tags)
	labels := widget.GetLabels()
	if labels == nil {
		labels = map[string]string{}
	}
	labels[sizeLabel] = string(widget.Spec.Size)
	widget.SetLabels(labels)

	action := strings.TrimPrefix(req.GetOperation().String(), "OPERATION_")
	widgetsAdmitted.WithLabelValues("mutate", action).Inc()
	widgetsAdmitted.WithLabelValues("validate", action).Inc()
	if widget.Spec.Title == "" {
		return deny("spec.title is required", http.StatusUnprocessableEntity), nil
	}
	if len(widget.Spec.Tags) > maxTags {
		return deny(fmt.Sprintf("a widget has at most %d tags, not %d", maxTags, len(widget.Spec.Tags)), http.StatusUnprocessableEntity), nil
	}
	raw, err := json.Marshal(&widget)
	if err != nil {
		return nil, err
	}
	return pluginproto.AdmissionReviewResponse_builder{Allowed: new(true), ObjectBytes: raw}.Build(), nil
}

func deny(message string, code int32) *pluginproto.AdmissionReviewResponse {
	return pluginproto.AdmissionReviewResponse_builder{Allowed: new(false), Error: pluginproto.StatusResult_builder{
		Status: new("Failure"), Reason: new("Invalid"), Message: &message, Code: &code,
	}.Build()}.Build()
}
