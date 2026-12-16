package devserver

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/grafana/grafana-plugin-sdk-go/v4/genproto/v3/plugin"
	"github.com/grafana/grafana-plugin-sdk-go/v4/plugin"
)

// fakeAdmission allows an object with a title, adding a label, and denies others.
type fakeAdmission struct {
	pluginproto.UnimplementedAdmissionServiceServer
	requests chan *pluginproto.AdmissionReviewRequest
}

func (f *fakeAdmission) AdmissionReview(_ context.Context, req *pluginproto.AdmissionReviewRequest) (*pluginproto.AdmissionReviewResponse, error) {
	f.requests <- req
	var obj map[string]any
	if err := json.Unmarshal(req.GetObjectBytes(), &obj); err != nil || obj["title"] == nil {
		return pluginproto.AdmissionReviewResponse_builder{
			Error: pluginproto.StatusResult_builder{Status: new("Failure"), Message: new("title is required"), Code: new(int32(422))}.Build(),
		}.Build(), nil
	}
	obj["labels"] = map[string]any{"checked": "true"}
	mutated, err := json.Marshal(obj)
	if err != nil {
		return nil, err
	}
	return pluginproto.AdmissionReviewResponse_builder{Allowed: new(true), Warnings: []string{"looks fine"}, ObjectBytes: mutated}.Build(), nil
}

// fakeConversion sets each object's apiVersion to the target's.
type fakeConversion struct {
	pluginproto.UnimplementedConversionServiceServer
	requests chan *pluginproto.ConvertObjectsRequest
}

func (f *fakeConversion) ConvertObjects(_ context.Context, req *pluginproto.ConvertObjectsRequest) (*pluginproto.ConvertObjectsResponse, error) {
	f.requests <- req
	converted := make([]*pluginproto.ConvertObjectsResponse_Object, len(req.GetObjects()))
	for i, raw := range req.GetObjects() {
		var obj map[string]any
		if err := json.Unmarshal(raw, &obj); err != nil {
			return nil, err
		}
		obj["apiVersion"] = req.GetTarget().GetGroup() + "/" + req.GetTarget().GetVersion()
		out, err := json.Marshal(obj)
		if err != nil {
			return nil, err
		}
		converted[i] = pluginproto.ConvertObjectsResponse_Object_builder{Raw: out}.Build()
	}
	return pluginproto.ConvertObjectsResponse_builder{Uid: new(req.GetUid()), Converted: converted}.Build(), nil
}

func TestAdmission(t *testing.T) {
	admission := &fakeAdmission{requests: make(chan *pluginproto.AdmissionReviewRequest, 1)}
	hs := newTestServer(t, startPluginWith(t, plugin.Handlers{Admission: admission}, nil))

	t.Run("mutated and allowed", func(t *testing.T) {
		code, out := post(t, hs.URL+"/api/admission", `{"request": {
			"operation": "update",
			"object": {"apiVersion": "example.grafana.app/v1", "kind": "Thing", "metadata": {"namespace": "stacks-1"}, "title": "new"},
			"oldObject": {"apiVersion": "example.grafana.app/v1", "kind": "Thing", "metadata": {"namespace": "stacks-1"}, "title": "old"}
		}}`)
		require.Equal(t, http.StatusOK, code)
		require.Equal(t, "OK", out.Code, out.Message)

		req := <-admission.requests
		require.Equal(t, pluginproto.AdmissionReviewRequest_OPERATION_UPDATE, req.GetOperation())
		require.Equal(t, "example.grafana.app", req.GetKind().GetGroup())
		require.Equal(t, "v1", req.GetKind().GetVersion())
		require.Equal(t, "Thing", req.GetKind().GetKind())
		require.Equal(t, "stacks-1", req.GetNamespace())
		require.JSONEq(t, `{"apiVersion":"example.grafana.app/v1","kind":"Thing","metadata":{"namespace":"stacks-1"},"title":"old"}`, string(req.GetOldObjectBytes()))

		var result admissionResult
		require.NoError(t, json.Unmarshal(out.Response, &result))
		require.True(t, result.Allowed)
		require.Equal(t, []string{"looks fine"}, result.Warnings)
		require.Equal(t, gvk{Group: "example.grafana.app", Version: "v1", Kind: "Thing"}, result.Kind)
		require.JSONEq(t, `{"apiVersion":"example.grafana.app/v1","kind":"Thing","metadata":{"namespace":"stacks-1"},"title":"new","labels":{"checked":"true"}}`, string(result.Object))
		require.Empty(t, result.Error)
	})

	t.Run("denied, with the kind given", func(t *testing.T) {
		code, out := post(t, hs.URL+"/api/admission", `{"request": {
			"kind": {"group": "other.grafana.app", "version": "v2", "kind": "Other"},
			"object": {"metadata": {"name": "x"}}
		}}`)
		require.Equal(t, http.StatusOK, code)
		req := <-admission.requests
		require.Equal(t, pluginproto.AdmissionReviewRequest_OPERATION_CREATE, req.GetOperation())
		require.Equal(t, "other.grafana.app", req.GetKind().GetGroup())
		require.Empty(t, req.GetNamespace())

		var result admissionResult
		require.NoError(t, json.Unmarshal(out.Response, &result))
		require.False(t, result.Allowed)
		require.Empty(t, result.Object)
		require.JSONEq(t, `{"status":"Failure","message":"title is required","code":422}`, string(result.Error))
	})

	t.Run("bad requests", func(t *testing.T) {
		for _, body := range []string{
			`{"request": {}}`,
			`{"request": {"operation": "PATCH", "object": {"apiVersion": "g/v1", "kind": "K"}}}`,
			`{"request": {"object": {"metadata": {}}}}`,
			`{"request": {"object": [1]}}`,
		} {
			code, _ := post(t, hs.URL+"/api/admission", body)
			require.Equal(t, http.StatusBadRequest, code, body)
		}
	})
}

func TestConversion(t *testing.T) {
	conversion := &fakeConversion{requests: make(chan *pluginproto.ConvertObjectsRequest, 1)}
	hs := newTestServer(t, startPluginWith(t, plugin.Handlers{Conversion: conversion}, nil))

	code, out := post(t, hs.URL+"/api/conversion", `{"request": {
		"target": {"version": "v2"},
		"uid": "abc",
		"objects": [
			{"apiVersion": "example.grafana.app/v1", "kind": "Thing", "metadata": {"name": "a", "namespace": "default"}},
			{"apiVersion": "example.grafana.app/v1", "kind": "Thing", "metadata": {"name": "b", "namespace": "default"}}
		]
	}}`)
	require.Equal(t, http.StatusOK, code)
	require.Equal(t, "OK", out.Code, out.Message)

	req := <-conversion.requests
	require.Equal(t, "example.grafana.app", req.GetTarget().GetGroup())
	require.Equal(t, "v2", req.GetTarget().GetVersion())
	require.Equal(t, "Thing", req.GetTarget().GetKind())
	require.Equal(t, "default", req.GetNamespace())
	require.Equal(t, "abc", req.GetUid())
	require.Len(t, req.GetObjects(), 2)

	var result conversionResult
	require.NoError(t, json.Unmarshal(out.Response, &result))
	require.Equal(t, gvk{Group: "example.grafana.app", Version: "v2", Kind: "Thing"}, result.Target)
	require.Equal(t, "default", result.Namespace)
	require.Equal(t, "abc", result.UID)
	require.Len(t, result.Converted, 2)
	require.JSONEq(t, `{"apiVersion":"example.grafana.app/v2","kind":"Thing","metadata":{"name":"b","namespace":"default"}}`, string(result.Converted[1].Object))

	t.Run("objects in different namespaces", func(t *testing.T) {
		code, _ := post(t, hs.URL+"/api/conversion", `{"request": {"target": {"version": "v2"}, "objects": [
			{"apiVersion": "g/v1", "kind": "K", "metadata": {"namespace": "a"}},
			{"apiVersion": "g/v1", "kind": "K", "metadata": {"namespace": "b"}}
		]}}`)
		require.Equal(t, http.StatusOK, code)
		require.Empty(t, (<-conversion.requests).GetNamespace())
	})

	t.Run("bad requests", func(t *testing.T) {
		for _, body := range []string{
			`{"request": {"target": {"version": "v2"}, "objects": []}}`,
			`{"request": {"target": {}, "objects": [{"apiVersion": "g/v1", "kind": "K"}]}}`,
			`{"request": {"target": {"version": "v2"}, "objects": [{"metadata": {}}]}}`,
			`{"request": {"target": {"version": "v2"}, "objects": [null]}}`,
		} {
			code, _ := post(t, hs.URL+"/api/conversion", body)
			require.Equal(t, http.StatusBadRequest, code, body)
		}
	})
}

func TestDefaultsParse(t *testing.T) {
	for name, raw := range map[string]string{"admission": defaultAdmission, "conversion": defaultConversion} {
		t.Run(name, func(t *testing.T) {
			var err error
			if name == "admission" {
				var in admissionRequest
				require.NoError(t, json.Unmarshal([]byte(raw), &in, json.RejectUnknownMembers(true)))
				_, err = in.build(&pluginproto.AdmissionReviewRequest{})
			} else {
				var in conversionRequest
				require.NoError(t, json.Unmarshal([]byte(raw), &in, json.RejectUnknownMembers(true)))
				_, err = in.build(&pluginproto.ConvertObjectsRequest{})
			}
			require.NoError(t, err)
		})
	}
}

func TestManagedResourceIdentity(t *testing.T) {
	object := jsontext.Value(`{"apiVersion":"example.grafana.app/v1","kind":"Settings","metadata":{"namespace":"tenant-a","name":"settings-a","resourceVersion":"9"}}`)
	health := new(pluginproto.CheckHealthRequest)
	require.NoError(t, (healthRequest{Resource: object, ResourceType: "settings"}).build(health))
	query := new(pluginproto.QueryChunkedDataRequest)
	require.NoError(t, (queryRequest{Resource: object, ResourceType: "settings"}).build(query, time.Now()))
	for _, parent := range []*pluginproto.ResourceObject{health.GetResource(), query.GetResource()} {
		require.Equal(t, "settings", parent.GetResource())
		require.Equal(t, "example.grafana.app", parent.GetGroup())
		require.Equal(t, "v1", parent.GetVersion())
		require.Equal(t, "tenant-a", parent.GetNamespace())
		require.Equal(t, "settings-a", parent.GetName())
		require.Equal(t, "9", parent.GetRv())
	}
}
