package resourceclient

import (
	jsonv1 "encoding/json"
	"encoding/json/v2"
	"errors"
	"net/http"

	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/apistatus"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// Kubernetes status object version & kind.
const (
	StatusAPIVersion = "v1"
	StatusKind       = "Status"
)

// Interface assertions.
// We need to make sure that ServerResponseError implements error and apierrors.APIStatus.
var (
	_ error               = (*ServerResponseError)(nil)
	_ apierrors.APIStatus = (*ServerResponseError)(nil)
)

// ServerResponseError contains an HTTP status code and the underlying request error.
// It implements apierrors.APIStatus for callers that inspect API status details.
type ServerResponseError struct {
	err        error
	statusCode int32
	statusMsg  string
}

// NewServerResponseError creates a new instance of ServerResponseError
func NewServerResponseError(err error, statusCode int32) *ServerResponseError {
	return &ServerResponseError{
		err:        err,
		statusCode: statusCode,
		statusMsg:  err.Error(),
	}
}

// Error returns the Error() of the underlying request error
func (s *ServerResponseError) Error() string {
	return s.statusMsg
}

// Status returns the status of the ServerResponseError.
func (s *ServerResponseError) Status() metav1.Status {
	return metav1.Status{
		APIVersion: StatusAPIVersion,
		Kind:       StatusKind,
		Status:     metav1.StatusFailure,
		Message:    s.statusMsg,
		Reason:     metav1.StatusReasonUnknown,
		Code:       s.statusCode,
	}
}

// Unwrap returns the underlying request error
func (s *ServerResponseError) Unwrap() error {
	return s.err
}

// ParseAPIError parses an API error response.
// It will try to parse the body or the error into a standard API status error,
// and will fall back to returning a ServerResponseError otherwise.
func ParseAPIError(responseBytes []byte, statusCode int, err error) error {
	if len(responseBytes) > 0 {
		var parsed metav1.Status
		// If we can parse the response body, use the error contained there instead, because it's clearer
		if e := json.Unmarshal(responseBytes, &parsed, jsonv1.DefaultOptionsV1());
		// Make sure the response is a valid Kubernetes status object
		e == nil &&
			parsed.APIVersion == StatusAPIVersion &&
			parsed.Kind == StatusKind {
			return &apierrors.StatusError{
				ErrStatus: parsed,
			}
		}
	}

	if err != nil {
		if statusErr, ok := errors.AsType[*apierrors.StatusError](err); ok {
			return statusErr
		}
	}

	if statusCode == 0 {
		// A zero status means no HTTP response was received
		// before the proper error (including proper status code) could be returned.
		// In this case, we should return a generic 503 error (since the semantics are the same).
		return NewServerResponseError(err, http.StatusServiceUnavailable)
	}

	if statusCode >= 300 {
		return NewServerResponseError(err, int32(statusCode)) // nolint: gosec
	}

	return err
}

// StatusFromError reads an API status from a local error or a gRPC status,
// or falls back to a generic error with the status code 500.
func StatusFromError(err error) (apierrors.APIStatus, bool) {
	if err == nil {
		return nil, false
	}

	if status, ok := apistatus.FromError(err); ok {
		return status, true
	}

	return NewServerResponseError(err, http.StatusInternalServerError), false
}
