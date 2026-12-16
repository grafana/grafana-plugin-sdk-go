package resource_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/grafana/grafana-plugin-sdk-go/v3/apis/appmanifest/v1alpha2"
	"github.com/grafana/grafana-plugin-sdk-go/v3/resource"
)

func TestAccessor_Errors(t *testing.T) {
	_, err := resource.Accessor(nil)
	require.Error(t, err)

	_, err = resource.Accessor(&struct{ Name string }{})
	require.Error(t, err)
}

func TestAccessor_OfAccessor(t *testing.T) {
	m, err := resource.Accessor(&resource.UntypedObject{})
	require.NoError(t, err)
	again, err := resource.Accessor(m)
	require.NoError(t, err)
	assert.Same(t, m, again)
}

func TestAccessor_GeneratedKind(t *testing.T) {
	obj := v1alpha2.NewAppManifest()
	obj.SetName("app")
	obj.SetNamespace("default")
	obj.SetGroupVersionKind(v1alpha2.AppManifestKind().GroupVersionKind())
	obj.Spec.AppName = "example"

	m, err := resource.Accessor(obj)
	require.NoError(t, err)

	assert.Equal(t, "app", m.GetName())
	assert.Equal(t, v1alpha2.AppManifestKind().GroupVersionKind(), m.GetGroupVersionKind())
	rt, ok := m.GetRuntimeObject()
	require.True(t, ok)
	assert.Same(t, obj, rt)

	m.SetCreatedBy("user:1")
	m.SetUpdatedBy("user:2")
	m.SetFolder("folder-1")
	m.SetMessage("commit message")
	assert.Equal(t, map[string]string{
		resource.AnnoKeyCreatedBy: "user:1",
		resource.AnnoKeyUpdatedBy: "user:2",
		resource.AnnoKeyFolder:    "folder-1",
		resource.AnnoKeyMessage:   "commit message",
	}, obj.GetAnnotations())
	assert.Equal(t, "user:1", m.GetCreatedBy())
	assert.Equal(t, "user:2", m.GetUpdatedBy())
	assert.Equal(t, "folder-1", m.GetFolder())
	assert.Equal(t, "commit message", m.GetMessage())

	spec, err := m.GetSpec()
	require.NoError(t, err)
	assert.Equal(t, obj.Spec, spec)

	status, err := m.GetStatus()
	require.NoError(t, err)
	assert.Equal(t, obj.Status, status)

	newSpec := obj.Spec
	newSpec.AppName = "renamed"
	require.NoError(t, m.SetSpec(newSpec))
	assert.Equal(t, "renamed", obj.Spec.AppName)
	require.Error(t, m.SetSpec("not a spec"))

	assert.Equal(t, resource.Identifier{Namespace: "default", Name: "app"}, resource.IdentifierOf(obj))
	assert.Equal(t, resource.FullIdentifier{
		Namespace: "default",
		Name:      "app",
		Group:     v1alpha2.AppManifestKind().Group(),
		Version:   v1alpha2.AppManifestKind().Version(),
		Kind:      v1alpha2.AppManifestKind().Kind(),
	}, resource.FullIdentifierOf(obj))
}

func TestAccessor_SetAnnotation(t *testing.T) {
	obj := &resource.UntypedObject{}
	m, err := resource.Accessor(obj)
	require.NoError(t, err)

	m.SetAnnotation("a", "1")
	assert.Equal(t, "1", m.GetAnnotation("a"))
	m.SetAnnotation("a", "")
	assert.Nil(t, obj.GetAnnotations(), "removing the last annotation leaves no map")
	m.SetAnnotation("b", "")
	assert.Nil(t, obj.GetAnnotations())
}

func TestAccessor_OldAnnotationKeys(t *testing.T) {
	obj := &resource.UntypedObject{}
	obj.SetAnnotations(map[string]string{
		"grafana.com/createdBy":       "old-creator",
		"grafana.com/updatedBy":       "old-updater",
		"grafana.com/updateTimestamp": "2024-01-02T03:04:05Z",
	})
	m, err := resource.Accessor(obj)
	require.NoError(t, err)

	assert.Equal(t, "old-creator", m.GetCreatedBy())
	assert.Equal(t, "old-updater", m.GetUpdatedBy())
	ts, err := m.GetUpdatedTimestamp()
	require.NoError(t, err)
	require.NotNil(t, ts)
	assert.Equal(t, time.Date(2024, 1, 2, 3, 4, 5, 0, time.UTC), *ts)

	// The current key wins when both are set.
	obj.Annotations[resource.AnnoKeyCreatedBy] = "creator"
	assert.Equal(t, "creator", m.GetCreatedBy())

	// Writes use the current keys only, and drop the old ones.
	m.SetCreatedBy("new-creator")
	m.SetUpdatedBy("new-updater")
	now := time.Date(2026, 5, 6, 7, 8, 9, 0, time.UTC)
	m.SetUpdatedTimestamp(&now)
	assert.Equal(t, map[string]string{
		resource.AnnoKeyCreatedBy:        "new-creator",
		resource.AnnoKeyUpdatedBy:        "new-updater",
		resource.AnnoKeyUpdatedTimestamp: "2026-05-06T07:08:09Z",
	}, obj.GetAnnotations())
}

func TestAccessor_UpdatedTimestamp(t *testing.T) {
	obj := &resource.UntypedObject{}
	m, err := resource.Accessor(obj)
	require.NoError(t, err)

	ts, err := m.GetUpdatedTimestamp()
	require.NoError(t, err)
	assert.Nil(t, ts)

	m.SetUpdatedTimestampMillis(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC).UnixMilli())
	ts, err = m.GetUpdatedTimestamp()
	require.NoError(t, err)
	require.NotNil(t, ts)
	assert.Equal(t, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), *ts)

	m.SetUpdatedTimestampMillis(0)
	assert.Empty(t, m.GetAnnotation(resource.AnnoKeyUpdatedTimestamp))

	m.SetAnnotation(resource.AnnoKeyUpdatedTimestamp, "yesterday")
	_, err = m.GetUpdatedTimestamp()
	require.Error(t, err)
}

func TestAccessor_ManagerProperties(t *testing.T) {
	tests := []struct {
		name    string
		anno    map[string]string
		want    resource.ManagerProperties
		managed bool
	}{{
		name: "not managed",
	}, {
		name: "identity and kind",
		anno: map[string]string{
			resource.AnnoKeyManagerIdentity:    "repo-1",
			resource.AnnoKeyManagerKind:        "repo",
			resource.AnnoKeyManagerAllowsEdits: "true",
		},
		want:    resource.ManagerProperties{Kind: resource.ManagerKindRepo, Identity: "repo-1", AllowsEdits: true},
		managed: true,
	}, {
		name: "kind without identity",
		anno: map[string]string{
			resource.AnnoKeyManagerKind: "terraform",
		},
	}, {
		name: "classic kind without identity",
		anno: map[string]string{
			resource.AnnoKeyManagerKind: "classic-file-provisioning",
		},
		want:    resource.ManagerProperties{Kind: resource.ManagerKindClassicFP}, //nolint:staticcheck
		managed: true,
	}, {
		name: "unknown kind",
		anno: map[string]string{
			resource.AnnoKeyManagerIdentity: "x",
			resource.AnnoKeyManagerKind:     "something-else",
		},
		want:    resource.ManagerProperties{Kind: resource.ManagerKindUnknown, Identity: "x"},
		managed: true,
	}, {
		name: "old repo name annotation",
		anno: map[string]string{
			"grafana.app/repoName": "old-repo",
		},
		want:    resource.ManagerProperties{Kind: resource.ManagerKindRepo, Identity: "old-repo"},
		managed: true,
	}}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			obj := &resource.UntypedObject{}
			obj.SetAnnotations(tt.anno)
			m, err := resource.Accessor(obj)
			require.NoError(t, err)
			got, managed := m.GetManagerProperties()
			assert.Equal(t, tt.managed, managed)
			assert.Equal(t, tt.want, got)
		})
	}

	t.Run("set", func(t *testing.T) {
		obj := &resource.UntypedObject{}
		obj.SetAnnotations(map[string]string{"grafana.app/repoName": "old-repo"})
		m, err := resource.Accessor(obj)
		require.NoError(t, err)

		m.SetManagerProperties(resource.ManagerProperties{Kind: resource.ManagerKindKubectl, Identity: "k", Suspended: true})
		assert.Equal(t, map[string]string{
			resource.AnnoKeyManagerKind:      "kubectl",
			resource.AnnoKeyManagerIdentity:  "k",
			resource.AnnoKeyManagerSuspended: "true",
		}, obj.GetAnnotations())

		m.SetManagerProperties(resource.ManagerProperties{})
		assert.Nil(t, obj.GetAnnotations())
	})
}

func TestAccessor_SourceProperties(t *testing.T) {
	tests := []struct {
		name  string
		anno  map[string]string
		want  resource.SourceProperties
		found bool
	}{{
		name: "none",
	}, {
		name: "all",
		anno: map[string]string{
			resource.AnnoKeySourcePath:      "a/b.json",
			resource.AnnoKeySourceChecksum:  "abc",
			resource.AnnoKeySourceTimestamp: "1700000000000",
		},
		want:  resource.SourceProperties{Path: "a/b.json", Checksum: "abc", TimestampMillis: 1700000000000},
		found: true,
	}, {
		// Grafana's copy reports found only when the timestamp fails to parse.
		name:  "timestamp only",
		anno:  map[string]string{resource.AnnoKeySourceTimestamp: "1700000000000"},
		want:  resource.SourceProperties{TimestampMillis: 1700000000000},
		found: true,
	}, {
		name: "invalid timestamp only",
		anno: map[string]string{resource.AnnoKeySourceTimestamp: "soon"},
	}, {
		name: "old repo annotations",
		anno: map[string]string{
			"grafana.app/repoPath":      "old/path.json",
			"grafana.app/repoHash":      "def",
			"grafana.app/repoTimestamp": "42",
		},
		want:  resource.SourceProperties{Path: "old/path.json", Checksum: "def", TimestampMillis: 42},
		found: true,
	}}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			obj := &resource.UntypedObject{}
			obj.SetAnnotations(tt.anno)
			m, err := resource.Accessor(obj)
			require.NoError(t, err)
			got, found := m.GetSourceProperties()
			assert.Equal(t, tt.found, found)
			assert.Equal(t, tt.want, got)
		})
	}

	t.Run("set", func(t *testing.T) {
		obj := &resource.UntypedObject{}
		m, err := resource.Accessor(obj)
		require.NoError(t, err)
		props := resource.SourceProperties{Path: "p", Checksum: "c", TimestampMillis: 7}
		m.SetSourceProperties(props)
		got, found := m.GetSourceProperties()
		assert.True(t, found)
		assert.Equal(t, props, got)

		m.SetSourceProperties(resource.SourceProperties{})
		assert.Nil(t, obj.GetAnnotations())
	})
}

func TestAccessor_TypedSpecStatusObject(t *testing.T) {
	type spec struct{ Title string }
	type status struct{ Ready bool }
	obj := &resource.TypedSpecStatusObject[spec, status]{Spec: spec{Title: "hello"}}
	m, err := resource.Accessor(obj)
	require.NoError(t, err)

	assert.Equal(t, "hello", m.FindTitle("default"))
	require.NoError(t, m.SetStatus(status{Ready: true}))
	got, err := m.GetStatus()
	require.NoError(t, err)
	assert.Equal(t, status{Ready: true}, got)

	vals := resource.InlineSecureValues{"token": {Name: "ref"}}
	require.NoError(t, m.SetSecureValues(vals))
	secure, err := m.GetSecureValues()
	require.NoError(t, err)
	assert.Equal(t, vals, secure)
}

func TestAccessor_Unstructured(t *testing.T) {
	u := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "example.grafana.app/v1",
		"kind":       "Thing",
		"metadata":   map[string]any{"name": "a"},
		"spec":       map[string]any{"title": "from spec"},
		"status":     map[string]any{"ok": true},
		"secure": map[string]any{
			"token": map[string]any{"create": "s3cr3t", "description": "a token"},
			"other": map[string]any{"name": "ref"},
		},
	}}

	for name, obj := range map[string]any{
		"unstructured": u,
		"wrapper":      resource.NewUnstructuredWrapper(u),
	} {
		t.Run(name, func(t *testing.T) {
			m, err := resource.Accessor(obj)
			require.NoError(t, err)

			assert.Equal(t, schema.GroupVersionKind{Group: "example.grafana.app", Version: "v1", Kind: "Thing"}, m.GetGroupVersionKind())
			assert.Equal(t, "from spec", m.FindTitle("default"))

			spec, err := m.GetSpec()
			require.NoError(t, err)
			assert.Equal(t, map[string]any{"title": "from spec"}, spec)
			status, err := m.GetStatus()
			require.NoError(t, err)
			assert.Equal(t, map[string]any{"ok": true}, status)
			assert.Equal(t, map[string]any{"status": map[string]any{"ok": true}}, m.GetSubresources())
			_, ok := m.GetSubresource("spec")
			assert.False(t, ok)

			secure, err := m.GetSecureValues()
			require.NoError(t, err)
			require.Len(t, secure, 2)
			token := secure["token"]
			assert.Equal(t, "s3cr3t", token.Create.DangerouslyExposeAndConsumeValue())
			require.NotNil(t, token.Description)
			assert.Equal(t, "a token", *token.Description)
			assert.Equal(t, "ref", secure["other"].Name)

			m.SetFolder("f")
			assert.Equal(t, "f", u.GetAnnotations()[resource.AnnoKeyFolder])
		})
	}
}

// plainObject is an API object with no spec or subresource methods.
type plainObject struct {
	metav1.TypeMeta
	metav1.ObjectMeta
	Spec   plainSpec
	Status plainStatus
	Scale  int `json:"scale"`
	Secure plainSecure
}

type plainSpec struct{ Name string }
type plainStatus struct{ Count int }
type plainSecure struct {
	Password resource.InlineSecureValue `json:"password,omitempty"`
	Token    resource.InlineSecureValue `json:"token"`
}

func TestAccessor_Reflection(t *testing.T) {
	obj := &plainObject{Spec: plainSpec{Name: "named"}}
	m, err := resource.Accessor(obj)
	require.NoError(t, err)

	assert.Equal(t, "named", m.FindTitle("default"))

	require.NoError(t, m.SetSpec(plainSpec{Name: "other"}))
	assert.Equal(t, "other", obj.Spec.Name)
	require.Error(t, m.SetSpec("wrong type"))

	require.NoError(t, m.SetStatus(plainStatus{Count: 3}))
	status, err := m.GetStatus()
	require.NoError(t, err)
	assert.Equal(t, plainStatus{Count: 3}, status)

	assert.Equal(t, map[string]any{"Status": plainStatus{Count: 3}, "scale": 0}, m.GetSubresources())
	require.NoError(t, m.SetSubresource("scale", 2))
	scale, ok := m.GetSubresource("scale")
	require.True(t, ok)
	assert.Equal(t, 2, scale)
	require.Error(t, m.SetSubresource("scale", "two"))
	require.Error(t, m.SetSubresource("missing", 1))
	_, ok = m.GetSubresource("Secure")
	assert.False(t, ok)

	require.NoError(t, m.SetSecureValues(resource.InlineSecureValues{"password": {Name: "pw"}}))
	assert.Equal(t, "pw", obj.Secure.Password.Name)
	secure, err := m.GetSecureValues()
	require.NoError(t, err)
	assert.Equal(t, resource.InlineSecureValues{"password": {Name: "pw"}}, secure)
	require.Error(t, m.SetSecureValues(resource.InlineSecureValues{"unknown": {Name: "x"}}))

	obj.APIVersion = "example.grafana.app/v2"
	obj.Kind = "Plain"
	assert.Equal(t, schema.GroupVersionKind{Group: "example.grafana.app", Version: "v2", Kind: "Plain"}, m.GetGroupVersionKind())
	_, ok = m.GetRuntimeObject()
	assert.False(t, ok)
}

func TestAccessor_WrappedObject(t *testing.T) {
	type spec struct{ Title string }
	type status struct{ Ready bool }
	inner := &resource.TypedSpecStatusObject[spec, status]{Spec: spec{Title: "inner"}}
	wrapped := resource.NewWrappedObject(inner)
	m, err := resource.Accessor(wrapped)
	require.NoError(t, err)

	assert.Equal(t, "inner", m.FindTitle("default"))
	require.NoError(t, m.SetStatus(status{Ready: true}))
	assert.True(t, inner.Status.Ready)
	rt, ok := m.GetRuntimeObject()
	require.True(t, ok)
	assert.Same(t, wrapped, rt)

	cpy, ok := wrapped.DeepCopyObject().(*resource.WrappedObject[*resource.TypedSpecStatusObject[spec, status]])
	require.True(t, ok)
	assert.NotSame(t, inner, cpy.Object)
	assert.Equal(t, inner.Spec, cpy.Object.Spec)
}
