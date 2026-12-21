package conversion

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	pluginproto "github.com/grafana/grafana-plugin-sdk-go/v3/genproto/v3/plugin"
	"github.com/grafana/grafana-plugin-sdk-go/v3/manifest"
)

type backendFunc func(context.Context, *pluginproto.ConvertObjectsRequest) (*pluginproto.ConvertObjectsResponse, error)

func (f backendFunc) ConvertObjects(ctx context.Context, req *pluginproto.ConvertObjectsRequest) (*pluginproto.ConvertObjectsResponse, error) {
	return f(ctx, req)
}

func request(objects ...string) *pluginproto.ConvertObjectsRequest {
	target := pluginproto.GroupVersionKind_builder{Group: new("example.test"), Version: new("v2"), Kind: new("Thing")}.Build()
	req := pluginproto.ConvertObjectsRequest_builder{Target: target, Uid: new("batch"), Namespace: new("tenant")}
	for _, object := range objects {
		req.Objects = append(req.Objects, []byte(object))
	}
	return req.Build()
}

func withBackend(t *testing.T, backend pluginproto.ConversionServiceServer) *Converter {
	t.Helper()
	g := group(t, "object")
	d := g.Kinds["Thing"]
	d.Hooks.Conversions = append(d.Hooks.Conversions, manifest.ObjectConversion{Engine: "plugin"})
	g.Kinds["Thing"] = d
	c, err := New(g, backend)
	require.NoError(t, err)
	return c
}

func TestMixedBatch(t *testing.T) {
	const (
		first = `{"kind":"Thing","apiVersion":"example.test/v0","id":1}`
		local = `{"kind":"Thing","apiVersion":"example.test/v1","spec":{"values":[4]}}`
		same  = `{"kind":"Thing","apiVersion":"example.test/v2","id":3}`
		last  = `{"kind":"Thing","apiVersion":"example.test/v0","id":4}`
	)
	req := request(first, local, same, last)
	calls := 0
	c := withBackend(t, backendFunc(func(ctx context.Context, in *pluginproto.ConvertObjectsRequest) (*pluginproto.ConvertObjectsResponse, error) {
		calls++
		require.Equal(t, "tenant", in.GetNamespace())
		require.Equal(t, "batch", in.GetUid())
		require.Equal(t, "v2", in.GetTarget().GetVersion())
		require.Equal(t, [][]byte{[]byte(first), []byte(last)}, in.GetObjects())
		return pluginproto.ConvertObjectsResponse_builder{Converted: []*pluginproto.ConvertObjectsResponse_Object{
			pluginproto.ConvertObjectsResponse_Object_builder{Raw: []byte(`{"kind":"Thing","apiVersion":"example.test/v2","id":1}`), Warnings: []string{"first"}}.Build(),
			pluginproto.ConvertObjectsResponse_Object_builder{Raw: []byte(`{"kind":"Thing","apiVersion":"example.test/v2","id":4}`), Warnings: []string{"last"}}.Build(),
		}}.Build(), nil
	}))
	rsp, err := c.ConvertObjects(t.Context(), req)
	require.NoError(t, err)
	require.Equal(t, 1, calls)
	require.Equal(t, "batch", rsp.GetUid())
	out := rsp.GetConverted()
	require.Len(t, out, 4)
	require.Equal(t, []string{"first"}, out[0].GetWarnings())
	require.JSONEq(t, `{"kind":"Thing","apiVersion":"example.test/v2","spec":{"values":[4]}}`, string(out[1].GetRaw()))
	require.Equal(t, same, string(out[2].GetRaw()))
	require.Equal(t, []string{"last"}, out[3].GetWarnings())
	require.Len(t, req.GetObjects(), 4)
	for _, bad := range []string{`{"kind":"Other","apiVersion":"example.test/v2"}`, `{"kind":"Thing","apiVersion":"other/v1"}`, `{"kind":"Thing","apiVersion":"example.test/v1","spec":{"values":[9007199254740993]}}`, "{"} {
		_, err = c.ConvertObjects(t.Context(), request(first, bad))
		require.Error(t, err)
	}
	require.Equal(t, 1, calls)
}

func TestBatchFallback(t *testing.T) {
	req := request(`{"kind":"Thing","apiVersion":"example.test/v0","id":9007199254740993}`)
	c, err := New(group(t, "object"), nil)
	require.NoError(t, err)
	rsp, err := c.ConvertObjects(t.Context(), req)
	require.NoError(t, err)
	require.Contains(t, string(rsp.GetConverted()[0].GetRaw()), "9007199254740993")
	require.Contains(t, string(rsp.GetConverted()[0].GetRaw()), "example.test/v2")
	_, err = withBackend(t, nil).ConvertObjects(t.Context(), req)
	require.ErrorContains(t, err, "requires a plugin backend")
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err = c.ConvertObjects(ctx, req)
	require.ErrorIs(t, err, context.Canceled)
	_, err = c.ConvertObjects(t.Context(), nil)
	require.Error(t, err)
}

func TestBackendErrors(t *testing.T) {
	req := request(`{"kind":"Thing","apiVersion":"example.test/v0"}`)
	backendErr := errors.New("offline")
	for _, tc := range []struct {
		rsp  *pluginproto.ConvertObjectsResponse
		err  error
		want string
	}{
		{nil, backendErr, "offline"},
		{pluginproto.ConvertObjectsResponse_builder{Converted: []*pluginproto.ConvertObjectsResponse_Object{nil}}.Build(), nil, "objects[0]"},
		{pluginproto.ConvertObjectsResponse_builder{Converted: []*pluginproto.ConvertObjectsResponse_Object{{}}}.Build(), nil, "objects[0]"},
		{nil, nil, "no conversion response"},
		{&pluginproto.ConvertObjectsResponse{}, nil, "0 converted objects"},
	} {
		c := withBackend(t, backendFunc(func(context.Context, *pluginproto.ConvertObjectsRequest) (*pluginproto.ConvertObjectsResponse, error) {
			return tc.rsp, tc.err
		}))
		_, err := c.ConvertObjects(t.Context(), req)
		require.ErrorContains(t, err, tc.want)
	}
	status := &pluginproto.StatusResult{}
	c := withBackend(t, backendFunc(func(context.Context, *pluginproto.ConvertObjectsRequest) (*pluginproto.ConvertObjectsResponse, error) {
		return pluginproto.ConvertObjectsResponse_builder{Error: status}.Build(), nil
	}))
	rsp, err := c.ConvertObjects(t.Context(), req)
	require.NoError(t, err)
	require.Same(t, status, rsp.GetError())
	require.Equal(t, "batch", rsp.GetUid())
	require.Empty(t, rsp.GetConverted())
}

func TestScriptRejectsUnsafeInteger(t *testing.T) {
	c := withBackend(t, nil)
	_, err := c.ConvertObjects(t.Context(), request(`{"kind":"Thing","apiVersion":"example.test/v1","spec":{"values":[4]},"metadata":{"generation":9007199254740993}}`))
	require.ErrorContains(t, err, "safe integer range")
}
