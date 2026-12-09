package v0adapter

import (
	"bytes"
	"context"
	"net/http"
	"net/url"
)

// HTTPResources serves resource calls with an http.Handler, as plugin-sdk v0's
// httpadapter.New does. The handler sees the request at "/" + Path; use
// [PluginContextFromContext] to get the PluginContext.
func HTTPResources(h http.Handler) CallResourceHandler {
	return CallResourceHandlerFunc(func(ctx context.Context, req *CallResourceRequest, sender CallResourceResponseSender) error {
		u, err := url.Parse("/" + req.URL)
		if err != nil {
			return err
		}
		httpReq, err := http.NewRequestWithContext(withPluginContext(ctx, req.PluginContext), req.Method, u.String(), bytes.NewReader(req.Body))
		if err != nil {
			return err
		}
		httpReq.RequestURI = u.RequestURI()
		for k, v := range req.Headers {
			httpReq.Header[k] = append([]string(nil), v...)
		}
		rw := &bufferedResponse{header: make(http.Header)}
		h.ServeHTTP(rw, httpReq)
		status := rw.status
		if status == 0 {
			status = http.StatusOK
		}
		return sender.Send(&CallResourceResponse{Status: status, Headers: rw.header, Body: rw.body.Bytes()})
	})
}

type bufferedResponse struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func (r *bufferedResponse) Header() http.Header { return r.header }

func (r *bufferedResponse) WriteHeader(status int) {
	if r.status == 0 {
		r.status = status
	}
}

func (r *bufferedResponse) Write(b []byte) (int, error) {
	if r.status == 0 {
		r.status = http.StatusOK
	}
	return r.body.Write(b)
}
