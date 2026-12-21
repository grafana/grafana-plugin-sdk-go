package testapp

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/grafana/grafana-plugin-sdk-go/v3/admission"
	"github.com/grafana/grafana-plugin-sdk-go/v3/genproto/v3/plugin"
	"github.com/grafana/grafana-plugin-sdk-go/v3/testapp/pkg/apis/manifestdata"
)

func TestWidgetAdmissionHooks(t *testing.T) {
	group := manifestdata.PluginManifest().APIs[0]
	reviewer, err := admission.New(group, nil)
	require.NoError(t, err)
	req := pluginproto.AdmissionReviewRequest_builder{
		Kind:        pluginproto.GroupVersionKind_builder{Group: &group.Group, Version: new("v1alpha1"), Kind: new("Widget")}.Build(),
		Operation:   pluginproto.AdmissionReviewRequest_OPERATION_CREATE.Enum(),
		ObjectBytes: []byte(`{"apiVersion":"testapp-app/v1alpha1","kind":"Widget","metadata":{"name":"test"},"spec":{"title":"","size":-5}}`),
	}.Build()
	rsp, err := reviewer.AdmissionReview(t.Context(), req)
	require.NoError(t, err)
	require.False(t, rsp.GetAllowed())
	require.Empty(t, rsp.GetObjectBytes())
	causes := rsp.GetError().GetDetails().GetCauses()
	require.Len(t, causes, 2)
	require.Equal(t, "spec.title", causes[0].GetField())
	require.Equal(t, "spec.size", causes[1].GetField())
	require.Equal(t, "Size must be positive", causes[1].GetMessage())
}
