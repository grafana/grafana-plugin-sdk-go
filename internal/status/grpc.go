package status

import (
	"context"
	"errors"

	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

const (
	sourceDomain = "grafana.plugin.v3"
	sourceReason = "ERROR_SOURCE"
)

// ExplicitSource reads the outer SDK wrapper or a source sent by a plugin.
func ExplicitSource(err error) Source {
	if e, ok := errors.AsType[interface {
		error
		ErrorSource() Source
	}](err); ok && e.ErrorSource().IsValid() {
		return e.ErrorSource()
	}
	if st, ok := status.FromError(err); ok && st != nil {
		for _, detail := range st.Details() {
			if info, ok := detail.(*errdetails.ErrorInfo); ok && isSourceDetail(info) {
				if source := Source(info.GetMetadata()["source"]); source.IsValid() {
					return source
				}
			}
		}
	}
	return ""
}

func isSourceDetail(info *errdetails.ErrorInfo) bool {
	return info.GetDomain() == sourceDomain && info.GetReason() == sourceReason
}

// SourceFromError leaves unclassified local errors unspecified until the RPC boundary.
func SourceFromError(err error) Source {
	if source := ExplicitSource(err); source != "" {
		return source
	}
	if isHTTPTimeoutError(err) || IsCancelledError(err) || status.Code(err) == codes.DeadlineExceeded {
		return SourceDownstream
	}
	return ""
}

// GRPCStatus sends a single source detail while preserving existing status details.
// A caller can reclassify an error received from another plugin.
func GRPCStatus(err error) *status.Status {
	if err == nil {
		return nil
	}
	source := SourceFromError(err)
	// The SDK wrapper adds no text. Let gRPC use the original status message.
	for {
		wrapped, ok := err.(ErrorWithSource) //nolint:errorlint // Only unwrap a direct source wrapper. Keep context added by fmt.Errorf.
		if !ok || wrapped.err == nil {
			break
		}
		err = wrapped.err
	}
	st, ok := status.FromError(err)
	if !ok && (errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)) {
		st = status.FromContextError(err)
	}
	return WithSourceDetail(st, source)
}

// WithSourceDetail replaces only the SDK source detail on an immutable status.
func WithSourceDetail(st *status.Status, source Source) *status.Status {
	if !source.IsValid() {
		source = DefaultSource
	}
	p := st.Proto()
	kept := p.Details[:0]
	for _, detail := range p.Details {
		var info errdetails.ErrorInfo
		if detail.MessageIs(&info) && detail.UnmarshalTo(&info) == nil && isSourceDetail(&info) {
			continue
		}
		kept = append(kept, detail)
	}
	p.Details = kept
	withSource, detailErr := status.FromProto(p).WithDetails(&errdetails.ErrorInfo{
		Domain: sourceDomain, Reason: sourceReason, Metadata: map[string]string{"source": string(source)},
	})
	if detailErr != nil {
		return st
	}
	return withSource
}
