// Package apistatus translates resource errors at the plugin RPC boundary.
package apistatus

import (
	"errors"
	"net/http"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"

	pluginproto "github.com/grafana/grafana-plugin-sdk-go/v3/genproto/v3/plugin"
	sdkstatus "github.com/grafana/grafana-plugin-sdk-go/v3/internal/status"
)

// RPCError retains a resource failure's HTTP code and reason across gRPC.
// A handler that already supplies a gRPC status chooses its own code and details.
func RPCError(err error) error {
	if err == nil {
		return nil
	}
	return rpcFailure{err}
}

// Keep the original error chain until gRPC serializes the status.
type rpcFailure struct{ error }

func (e rpcFailure) Unwrap() error { return e.error }

func (e rpcFailure) GRPCStatus() *status.Status {
	err := e.error
	var api apierrors.APIStatus
	if !errors.As(err, &api) {
		return sdkstatus.GRPCStatus(err)
	}
	s := api.Status()
	if _, grpcErr := status.FromError(err); grpcErr || s.Code < 400 || s.Code >= 600 {
		return sdkstatus.GRPCStatus(err)
	}
	message := s.Message
	if message == "" {
		message = err.Error()
	}
	st := status.New(grpcCode(s.Code, s.Reason), message)
	detail := Result(s)
	if withDetail, e := st.WithDetails(detail); e == nil {
		st = withDetail
	}
	return sdkstatus.WithSourceDetail(st, sdkstatus.SourceFromError(err))
}

// FromError extracts a local API status or reconstructs one from a failed RPC.
func FromError(err error) (apierrors.APIStatus, bool) {
	var api apierrors.APIStatus
	if errors.As(err, &api) {
		return api, true
	}
	st, ok := status.FromError(err)
	if !ok || st == nil {
		return nil, false
	}
	code, reason, mapped := httpStatusFromGRPC(st.Code())
	for _, detail := range st.Details() {
		if result, ok := detail.(*pluginproto.StatusResult); ok {
			c, r := result.GetCode(), metav1.StatusReason(result.GetReason())
			if c >= 400 && c < 600 && grpcCode(c, r) == st.Code() {
				s := Status(result)
				s.Message = st.Message()
				return &apierrors.StatusError{ErrStatus: s}, true
			}
		}
	}
	if !mapped {
		return nil, false
	}
	return &apierrors.StatusError{ErrStatus: metav1.Status{
		Status: metav1.StatusFailure, Code: code, Reason: reason, Message: st.Message(),
	}}, true
}

func grpcCode(code int32, reason metav1.StatusReason) codes.Code {
	switch code {
	case http.StatusBadRequest, http.StatusUnprocessableEntity:
		return codes.InvalidArgument
	case http.StatusUnauthorized:
		return codes.Unauthenticated
	case http.StatusForbidden:
		return codes.PermissionDenied
	case http.StatusNotFound:
		return codes.NotFound
	case http.StatusConflict:
		if reason == metav1.StatusReasonAlreadyExists {
			return codes.AlreadyExists
		}
		return codes.Aborted
	case http.StatusTooManyRequests:
		return codes.ResourceExhausted
	case http.StatusNotImplemented:
		return codes.Unimplemented
	case http.StatusBadGateway, http.StatusServiceUnavailable:
		return codes.Unavailable
	case http.StatusRequestTimeout, http.StatusGatewayTimeout:
		return codes.DeadlineExceeded
	default:
		return codes.Internal
	}
}

// httpStatusFromGRPC maps the codes that describe the caller's request. Codes
// such as FailedPrecondition and Internal describe a failing plugin, which the
// caller cannot fix, and stay a 500.
func httpStatusFromGRPC(code codes.Code) (int32, metav1.StatusReason, bool) {
	switch code {
	case codes.InvalidArgument, codes.OutOfRange:
		return http.StatusBadRequest, metav1.StatusReasonBadRequest, true
	case codes.Unauthenticated:
		return http.StatusUnauthorized, metav1.StatusReasonUnauthorized, true
	case codes.PermissionDenied:
		return http.StatusForbidden, metav1.StatusReasonForbidden, true
	case codes.NotFound:
		return http.StatusNotFound, metav1.StatusReasonNotFound, true
	case codes.AlreadyExists:
		return http.StatusConflict, metav1.StatusReasonAlreadyExists, true
	case codes.Aborted:
		return http.StatusConflict, metav1.StatusReasonConflict, true
	case codes.ResourceExhausted:
		return http.StatusTooManyRequests, metav1.StatusReasonTooManyRequests, true
	case codes.Unimplemented:
		return http.StatusNotImplemented, metav1.StatusReasonMethodNotAllowed, true
	case codes.Unavailable:
		return http.StatusServiceUnavailable, metav1.StatusReasonServiceUnavailable, true
	case codes.DeadlineExceeded:
		return http.StatusGatewayTimeout, metav1.StatusReasonTimeout, true
	default:
		return 0, "", false
	}
}

// Result preserves resource identity, retry hints and individual validation failures.
func Result(s metav1.Status) *pluginproto.StatusResult {
	if s.Code == 0 {
		s.Code = http.StatusInternalServerError
	}
	if s.Status == "" {
		s.Status = metav1.StatusFailure
	}
	result := pluginproto.StatusResult_builder{
		Status: new(s.Status), Code: new(s.Code), Message: new(s.Message), Reason: new(string(s.Reason)),
	}
	if d := s.Details; d != nil {
		details := pluginproto.StatusDetails_builder{
			Name: new(d.Name), Group: new(d.Group), Kind: new(d.Kind), Uid: new(string(d.UID)),
			RetryAfterSeconds: new(d.RetryAfterSeconds),
		}
		for _, cause := range d.Causes {
			details.Causes = append(details.Causes, pluginproto.StatusCause_builder{
				Reason: new(string(cause.Type)), Field: new(cause.Field), Message: new(cause.Message),
			}.Build())
		}
		result.Details = details.Build()
	}
	return result.Build()
}

// Status reads a failure reported by an admission or conversion handler.
func Status(result *pluginproto.StatusResult) metav1.Status {
	s := metav1.Status{
		Code: result.GetCode(), Status: result.GetStatus(), Reason: metav1.StatusReason(result.GetReason()), Message: result.GetMessage(),
	}
	if s.Code == 0 {
		s.Code = http.StatusInternalServerError
	}
	if s.Status == "" {
		s.Status = metav1.StatusFailure
	}
	if d := result.GetDetails(); d != nil {
		s.Details = &metav1.StatusDetails{
			Name: d.GetName(), Group: d.GetGroup(), Kind: d.GetKind(), UID: types.UID(d.GetUid()), RetryAfterSeconds: d.GetRetryAfterSeconds(),
		}
		for _, cause := range d.GetCauses() {
			s.Details.Causes = append(s.Details.Causes, metav1.StatusCause{
				Type: metav1.CauseType(cause.GetReason()), Field: cause.GetField(), Message: cause.GetMessage(),
			})
		}
	}
	return s
}
