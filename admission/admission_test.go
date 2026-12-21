package admission_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"

	"github.com/grafana/grafana-plugin-sdk-go/v3/admission"
	"github.com/grafana/grafana-plugin-sdk-go/v3/genproto/v3/plugin"
	"github.com/grafana/grafana-plugin-sdk-go/v3/manifest"
)

func group(h manifest.KindHooks) manifest.GroupDefinition {
	g := manifest.GroupDefinition{Group: "example.test", Kinds: map[string]manifest.KindDefinition{"Widget": {Plural: "Widgets", Resource: "widgets", Versions: map[string]manifest.VersionedKindDefinition{"v1": {}, "v2": {}}, Hooks: h}}}
	for _, version := range []string{"v1", "v2"} {
		g.Versions = append(g.Versions, manifest.VersionDefinition{Name: version, Served: true})
	}
	return g
}

func request(version, spec string) *pluginproto.AdmissionReviewRequest {
	return pluginproto.AdmissionReviewRequest_builder{
		Operation:   pluginproto.AdmissionReviewRequest_OPERATION_CREATE.Enum(),
		Kind:        pluginproto.GroupVersionKind_builder{Group: new("example.test"), Version: &version, Kind: new("Widget")}.Build(),
		ObjectBytes: []byte(fmt.Sprintf(`{"apiVersion":"example.test/%s","kind":"Widget","metadata":{"name":"demo","uid":"abc"},"spec":%s}`, version, spec)),
	}.Build()
}

func rule(engine, script string) manifest.AdmissionHook {
	return manifest.AdmissionHook{Operations: []manifest.AdmissionOperation{"CREATE"}, Default: &manifest.HookHandler{Engine: engine, Script: script}}
}

func TestValidateSlug(t *testing.T) {
	h := rule("risor", `(object.spec.slug ?? "") == "widget-" + object.metadata.name`)
	h.Default.Message = "Slug must match the widget name"
	h.Default.Field = "spec.slug"
	reviewer, err := admission.New(group(manifest.KindHooks{Validation: []manifest.AdmissionHook{h}}), nil)
	require.NoError(t, err)
	for spec, want := range map[string]bool{`{"slug":"widget-demo"}`: true, `{"slug":"demo"}`: false, `{}`: false} {
		rsp, err := reviewer.AdmissionReview(t.Context(), request("v1", spec))
		require.NoError(t, err)
		require.Equal(t, want, rsp.GetAllowed())
		require.Empty(t, rsp.GetObjectBytes())
		if !want {
			require.EqualValues(t, 422, rsp.GetError().GetCode())
			cause := rsp.GetError().GetDetails().GetCauses()[0]
			require.Equal(t, h.Default.Field, cause.GetField())
			require.Equal(t, h.Default.Message, cause.GetMessage())
		}
	}
}

func TestMutateThenValidate(t *testing.T) {
	m := rule("risor", `{...object, metadata: {name:"wrong", labels:{ok:"yes"}}, spec:{slug: object.metadata.name}}`)
	v := rule("risor", `object.spec.slug == object.metadata.name && object.metadata.uid == "abc"`)
	v.Versions = map[string]manifest.HookHandler{"v2": {Engine: "risor", Script: "false", Message: "disabled"}}
	reviewer, err := admission.New(group(manifest.KindHooks{Mutation: &m, Validation: []manifest.AdmissionHook{v}}), nil)
	require.NoError(t, err)
	req := request("v1", "{}")
	before := proto.CloneOf(req)
	rsp, err := reviewer.AdmissionReview(t.Context(), req)
	require.NoError(t, err)
	require.True(t, proto.Equal(before, req))
	require.True(t, rsp.GetAllowed())
	require.JSONEq(t, `{"apiVersion":"example.test/v1","kind":"Widget","metadata":{"name":"demo","uid":"abc","labels":{"ok":"yes"}},"spec":{"slug":"demo"}}`, string(rsp.GetObjectBytes()))
	rsp, err = reviewer.AdmissionReview(t.Context(), request("v2", "{}"))
	require.NoError(t, err)
	require.False(t, rsp.GetAllowed())
	require.Empty(t, rsp.GetObjectBytes())
	require.Equal(t, "disabled", rsp.GetError().GetMessage())
	req.SetOperation(pluginproto.AdmissionReviewRequest_OPERATION_DELETE)
	req.SetOldObjectBytes(req.GetObjectBytes())
	req.ClearObjectBytes()
	rsp, err = reviewer.AdmissionReview(t.Context(), req)
	require.NoError(t, err)
	require.True(t, rsp.GetAllowed())
	require.Empty(t, rsp.GetObjectBytes())
}

func TestOldObject(t *testing.T) {
	h := rule("risor", `version == "v1" && (operation == "DELETE" || object.spec.title == oldObject.spec.title)`)
	h.Operations = []manifest.AdmissionOperation{"UPDATE", "DELETE"}
	reviewer, err := admission.New(group(manifest.KindHooks{Validation: []manifest.AdmissionHook{h}}), nil)
	require.NoError(t, err)
	req := request("v1", `{"title":"new"}`)
	req.SetOperation(pluginproto.AdmissionReviewRequest_OPERATION_UPDATE)
	req.SetOldObjectBytes(request("v1", `{"title":"old"}`).GetObjectBytes())
	rsp, err := reviewer.AdmissionReview(t.Context(), req)
	require.NoError(t, err)
	require.False(t, rsp.GetAllowed())
	req.SetOperation(pluginproto.AdmissionReviewRequest_OPERATION_DELETE)
	req.ClearObjectBytes()
	rsp, err = reviewer.AdmissionReview(t.Context(), req)
	require.NoError(t, err)
	require.True(t, rsp.GetAllowed())
}

type backend struct {
	calls  int
	object []byte
	got    []byte
}

func (b *backend) AdmissionReview(_ context.Context, req *pluginproto.AdmissionReviewRequest) (*pluginproto.AdmissionReviewResponse, error) {
	b.calls++
	b.got = req.GetObjectBytes()
	return pluginproto.AdmissionReviewResponse_builder{Allowed: new(true), Warnings: []string{"warning"}, ObjectBytes: b.object}.Build(), nil
}

func TestPluginRouting(t *testing.T) {
	p := rule("plugin", "")
	m := rule("risor", `{...object,spec:{slug:object.metadata.name}}`)
	v := rule("risor", `object.spec.slug == object.metadata.name`)
	b := &backend{}
	run := func(m *manifest.AdmissionHook, validation ...manifest.AdmissionHook) (*pluginproto.AdmissionReviewResponse, error) {
		b.calls = 0
		reviewer, err := admission.New(group(manifest.KindHooks{Mutation: m, Validation: validation}), b)
		require.NoError(t, err)
		return reviewer.AdmissionReview(t.Context(), request("v1", "{}"))
	}
	rsp, err := run(&m, p, v)
	require.NoError(t, err)
	require.Equal(t, 1, b.calls)
	require.Equal(t, rsp.GetObjectBytes(), b.got)
	require.Contains(t, string(b.got), "slug")
	require.Equal(t, []string{"warning"}, rsp.GetWarnings())
	rsp, err = run(nil, p, rule("risor", "false"))
	require.NoError(t, err)
	require.False(t, rsp.GetAllowed())
	require.Zero(t, b.calls)
	b.object = request("v1", `{"slug":"demo"}`).GetObjectBytes()
	rsp, err = run(&p, p, v)
	require.NoError(t, err)
	require.Equal(t, 1, b.calls)
	require.True(t, rsp.GetAllowed())
	_, err = run(nil, p)
	require.ErrorContains(t, err, "only an allowed mutation")
	_, err = run(nil, p, rule("risor", `object.spec.missing == "bad"`))
	require.Error(t, err)
	require.Zero(t, b.calls)
}

func TestConcurrentAdmission(t *testing.T) {
	m := rule("risor", `{...object, spec:{slug:object.spec.title}}`)
	v := rule("risor", `object.spec.slug.startsWith("widget-")`)
	reviewer, err := admission.New(group(manifest.KindHooks{Mutation: &m, Validation: []manifest.AdmissionHook{v}}), nil)
	require.NoError(t, err)
	for i := range 16 {
		t.Run("review", func(t *testing.T) {
			t.Parallel()
			spec := `{"title":"widget-demo"}`
			if i%2 != 0 {
				spec = `{"title":"invalid"}`
			}
			rsp, err := reviewer.AdmissionReview(t.Context(), request("v1", spec))
			require.NoError(t, err)
			require.Equal(t, i%2 == 0, rsp.GetAllowed())
		})
	}
}

func TestMutationResults(t *testing.T) {
	for _, script := range []string{"true", "false", "object"} {
		h := rule("risor", script)
		h.Operations = []manifest.AdmissionOperation{"DELETE"}
		reviewer, err := admission.New(group(manifest.KindHooks{Mutation: &h}), nil)
		require.NoError(t, err)
		req := request("v1", "{}")
		req.SetOldObjectBytes(req.GetObjectBytes())
		req.ClearObjectBytes()
		req.SetOperation(pluginproto.AdmissionReviewRequest_OPERATION_DELETE)
		rsp, err := reviewer.AdmissionReview(t.Context(), req)
		if script == "object" {
			require.Error(t, err)
			continue
		}
		require.NoError(t, err)
		require.Equal(t, script == "true", rsp.GetAllowed())
		require.Empty(t, rsp.GetObjectBytes())
	}
}

// BenchmarkValidation includes request decoding and response construction.
func BenchmarkValidation(b *testing.B) {
	h := rule("risor", `object.spec.slug == object.metadata.name`)
	reviewer, err := admission.New(group(manifest.KindHooks{Validation: []manifest.AdmissionHook{h}}), nil)
	require.NoError(b, err)
	req := request("v1", `{"slug":"demo"}`)
	b.ReportAllocs()
	for b.Loop() {
		rsp, err := reviewer.AdmissionReview(b.Context(), req)
		if err != nil || !rsp.GetAllowed() {
			b.Fatalf("review: %v %v", rsp, err)
		}
	}
}
