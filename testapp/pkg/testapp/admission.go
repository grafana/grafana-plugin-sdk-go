package testapp

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/grafana/grafana-plugin-sdk-go/v3/app"
	testappv1 "github.com/grafana/grafana-plugin-sdk-go/v3/testapp/pkg/apis/testapp/v1"
)

const (
	// maxTags is the most tags a widget may have.
	maxTags = 5
	// sizeLabel is the label the mutator sets to a widget's size, so widgets can be listed by size.
	sizeLabel = "testapp.grafana.app/size"
)

// widgetMutator tidies v1 widgets before they are validated and stored: it trims the title,
// sorts the tags and drops duplicates, and labels the widget with its size.
type widgetMutator struct{}

func (widgetMutator) Mutate(_ context.Context, req *app.AdmissionRequest) (*app.MutatingResponse, error) {
	widget, ok := req.Object.(*testappv1.Widget)
	if !ok {
		return nil, fmt.Errorf("unexpected object type %T", req.Object)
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

	widgetsAdmitted.WithLabelValues("mutate", string(req.Action)).Inc()
	return &app.MutatingResponse{UpdatedObject: widget}, nil
}

// widgetValidator rejects v1 widgets without a title or with too many tags. It runs after
// widgetMutator, so it sees the trimmed title and the deduplicated tags.
type widgetValidator struct{}

func (widgetValidator) Validate(_ context.Context, req *app.AdmissionRequest) error {
	widget, ok := req.Object.(*testappv1.Widget)
	if !ok {
		return fmt.Errorf("unexpected object type %T", req.Object)
	}
	widgetsAdmitted.WithLabelValues("validate", string(req.Action)).Inc()
	if widget.Spec.Title == "" {
		return invalid("spec.title is required")
	}
	if len(widget.Spec.Tags) > maxTags {
		return invalid(fmt.Sprintf("a widget has at most %d tags, not %d", maxTags, len(widget.Spec.Tags)))
	}
	return nil
}

// admissionError rejects an admission request with a status code and a reason
// (resource.AdmissionError), which the host returns to the caller.
type admissionError struct {
	message string
}

func invalid(message string) error { return admissionError{message: message} }

func (e admissionError) Error() string { return e.message }
func (admissionError) StatusCode() int { return http.StatusUnprocessableEntity }
func (admissionError) Reason() string  { return "Invalid" }
