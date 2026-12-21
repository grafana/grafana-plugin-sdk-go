package plugin

import (
	"bytes"
	"encoding/json/v2"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	sdkmanifest "github.com/grafana/grafana-plugin-sdk-go/v3/manifest"
	"github.com/grafana/grafana-plugin-sdk-go/v3/routes"
)

func TestLoadManifest(t *testing.T) {
	d, err := LoadPluginManifest("testdata/plugin.api.json")
	require.NoError(t, err)
	require.Equal(t, "example-app", d.ID)
	require.Equal(t, "Example", d.Title)
	require.Equal(t, "An example plugin.", d.Description)
	require.Equal(t, "1.2.3", d.Version)
	require.Len(t, d.APIs, 2)
	require.Equal(t, []string{"example-app", "example.ext.grafana.app"}, manifestGroups(d.APIs))
	require.Equal(t, "v1", d.APIs[0].Versions[0].Name)
	require.Equal(t, []sdkmanifest.KindPermission{{Group: "folder.grafana.app", Resource: "folders", Actions: []sdkmanifest.KindPermissionAction{"get"}}}, d.Access.Kinds)
	require.Equal(t, []sdkmanifest.KindPermission{{Group: "other.ext.grafana.app", Resource: "widgets", Actions: []sdkmanifest.KindPermissionAction{"list"}}}, d.Access.Delegated)

	raw, err := os.ReadFile("testdata/plugin.api.json")
	require.NoError(t, err)
	fromReader, err := ReadPluginManifest(bytes.NewReader(raw))
	require.NoError(t, err)
	require.Equal(t, d, fromReader)

	var out bytes.Buffer
	require.NoError(t, WritePluginManifest(d, &out))
	var written struct {
		Spec struct {
			APIs []map[string]any `json:"apis"`
		} `json:"spec"`
	}
	require.NoError(t, json.Unmarshal(out.Bytes(), &written))
	require.Len(t, written.Spec.APIs, len(d.APIs))
	for i, api := range written.Spec.APIs {
		require.Equal(t, d.APIs[i].Group, api["group"])
		require.Contains(t, api, "versions")
		for _, field := range []string{"kind", "apiVersion", "spec", "metadata", "status"} {
			require.NotContains(t, api, field)
		}
	}
	roundTrip, err := ReadPluginManifest(&out)
	require.NoError(t, err)
	require.Equal(t, d, roundTrip)

	_, err = LoadPluginManifest(filepath.Join(t.TempDir(), "plugin.api.json"))
	require.ErrorIs(t, err, os.ErrNotExist)
}

func TestManifestValidation(t *testing.T) {
	for _, group := range []string{"example-app", "example-app.datasource.grafana.app", "example.ext.grafana.app", "nested.example.ext.grafana.app"} {
		m := appManifest("example-app")
		if group != m.ID {
			m.APIs = append(m.APIs, sdkmanifest.GroupDefinition{Group: group})
		}
		require.NoError(t, m.Validate())
	}
	for _, group := range []string{"", "other-app", "other-app.datasource.grafana.app", "nested.example-app.datasource.grafana.app", "example-app.datasource.grafana.app.evil", "example.grafana.app", "ext.grafana.app", ".ext.grafana.app", "*.ext.grafana.app", "UPPER.ext.grafana.app", "example.ext.grafana.app.evil", "a..ext.grafana.app"} {
		t.Run(group, func(t *testing.T) {
			require.Error(t, (sdkmanifest.PluginManifest{ID: "example-app", APIs: []sdkmanifest.GroupDefinition{settingsAPI("example-app"), {Group: group}}}).Validate())
		})
	}
	require.Error(t, (sdkmanifest.PluginManifest{}).Validate())
	require.ErrorContains(t, (sdkmanifest.PluginManifest{ID: "example-app", APIs: []sdkmanifest.GroupDefinition{{Group: "example-app"}, {Group: "example-app"}}}).Validate(), "duplicate group")
	require.Error(t, (sdkmanifest.PluginManifest{ID: "example-app", APIs: []sdkmanifest.GroupDefinition{{Group: "example-app", PreferredVersion: "missing"}}}).Validate())
}

func TestReadManifestErrors(t *testing.T) {
	raw, err := os.ReadFile("testdata/plugin.api.json")
	require.NoError(t, err)
	for _, tc := range []struct{ name, from, to, message string }{
		{"plugin version", "app.grafana.app/v1alpha1", "app.grafana.app/v9", "unsupported PluginManifest apiVersion"},

		{"plugin kind", "PluginManifest", "SomethingElse", "expected PluginManifest"},
		{"ownership", "example.ext.grafana.app", "other.grafana.app", "must match plugin ID"},
		{"duplicate group", "example.ext.grafana.app", "example-app", "duplicate group"},
		{"old name", `"title": "Example"`, `"name": "Example"`, "name"},
		{"bad property", `"title": "Example"`, `"title": 42`, "unmarshal"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, err := ReadPluginManifest(strings.NewReader(strings.ReplaceAll(string(raw), tc.from, tc.to)))
			require.ErrorContains(t, err, tc.message)
			require.Equal(t, sdkmanifest.PluginManifest{}, d)
		})
	}
	for _, input := range []string{"", "null", "[]", "{}", string(raw) + "{}",
		`{"apiVersion":"app.grafana.app/v1alpha1","kind":"PluginManifest","spec":null}`,
		`{"apiVersion":"app.grafana.app/v1alpha1","kind":"PluginManifest","spec":{"id":"example-app"}}`,
		`{"apiVersion":"app.grafana.app/v1alpha1","kind":"PluginManifest","spec":{"id":"example-app","server":true,"apis":[null]}}`,
	} {
		_, err := ReadPluginManifest(strings.NewReader(input))
		require.Error(t, err, input)
	}
}

func TestRunRejectsManifestBeforeStartup(t *testing.T) {
	oldTracer := setupTracer
	t.Cleanup(func() { setupTracer = oldTracer })
	setupTracer = func(string) (func(), error) { t.Fatal("invalid manifest reached startup"); return nil, nil }
	closeErr := errors.New("cleanup")
	err := (RunOpts{
		Manifest: sdkmanifest.PluginManifest{ID: "example-app", APIs: []sdkmanifest.GroupDefinition{{Group: "foreign.grafana.app"}}},
		Close:    func() error { return closeErr },
	}).Run()
	require.ErrorContains(t, err, "must match plugin ID")
	require.ErrorIs(t, err, closeErr)
}

func TestReadManifestPreservesProxy(t *testing.T) {
	const input = `{
		"apiVersion":"app.grafana.app/v1alpha1", "kind":"PluginManifest",
		"spec":{"id":"example-app","server":true,"apis":[{
			"group":"example-app","kinds":{` + settingsKindJSON + `},"versions":[{
				"name":"v1","openapi":{"paths":{"/proxy":{"post":{
					"operationId":"proxy","responses":{"200":{"description":"OK"}},
					"x-grafana-proxy":{"url":"https://example.com","reqAction":"example:read",
						"headers":[{"name":"X-Key","content":"{{ .SecureJsonData.key }}"}],
						"body":{"number":9007199254740993,"template":"{{ .JsonData.value }}"}}
				}}}}
			}]
		}]}
	}`
	manifest, err := ReadPluginManifest(strings.NewReader(input))
	require.NoError(t, err)
	operation := manifest.APIs[0].Versions[0].OpenAPI.Paths["/proxy"].Post
	target, found, err := routes.ProxyTargetFromOperation(operation)
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, "example:read", target.ReqAction)
	require.Equal(t, "{{ .SecureJsonData.key }}", target.Headers[0].Content)
	require.Contains(t, string(target.Body), "9007199254740993")
	require.Contains(t, string(target.Body), "{{ .JsonData.value }}")
}

func TestRunnableNames(t *testing.T) {
	for _, name := range []string{"a", "0", "sync", "sync-data", "abcdefghijklmno"} {
		t.Run(name, func(t *testing.T) {
			m := appManifest("example-app")
			m.Runnables = []sdkmanifest.Runnable{{Target: name}}
			require.NoError(t, m.Validate())
			_, err := selectRunners([]Runnable{testRunner{name: name}}, nil)
			require.NoError(t, err)
		})
	}
	for _, name := range []string{"", "abcdefghijklmnop", "all", "none", ".", "..", "../sync", "sync/job", `sync\job`, "Sync", "sync_job", "sync.job", "sync job", "sync,job", "-sync", "sync-", "同步", "sync\x00"} {
		t.Run(name, func(t *testing.T) {
			require.ErrorContains(t, (sdkmanifest.PluginManifest{ID: "example-app", Runnables: []sdkmanifest.Runnable{{Target: name}}}).Validate(), "invalid runnable target")
			_, err := selectRunners([]Runnable{testRunner{name: name}}, nil)
			require.ErrorContains(t, err, "invalid runner name")
		})
	}
	require.ErrorContains(t, (sdkmanifest.PluginManifest{ID: "example-app", Runnables: []sdkmanifest.Runnable{{Target: "sync"}, {Target: "sync"}}}).Validate(), "duplicate runnable")
}

func TestReadManifestCapabilities(t *testing.T) {
	m, err := LoadPluginManifest("testdata/plugin.api.json")
	require.NoError(t, err)
	require.True(t, m.Server)
	require.Equal(t, []sdkmanifest.Runnable{{Target: "sync", Description: "Synchronize remote data."}}, m.Runnables)
	for _, value := range []string{`"true"`, `1`, `{}`} {
		_, err := ReadPluginManifest(strings.NewReader(`{"apiVersion":"app.grafana.app/v1alpha1","kind":"PluginManifest","spec":{"id":"example-app","apis":[],"server":` + value + `}}`))
		require.Error(t, err)
	}
}

func TestRunnableTargetIsRequired(t *testing.T) {
	_, err := ReadPluginManifest(strings.NewReader(`{"apiVersion":"app.grafana.app/v1alpha1","kind":"PluginManifest","spec":{"id":"example-app","server":false,"apis":[],"runnable":[{"name":"worker","description":"Old name field"}]}}`))
	require.ErrorContains(t, err, "unknown object member")
}

func TestRunnableDescriptionOptional(t *testing.T) {
	manifest, err := ReadPluginManifest(strings.NewReader(`{"apiVersion":"app.grafana.app/v1alpha1","kind":"PluginManifest","spec":{"id":"example-app","server":false,"apis":[` + settingsAPIJSON("example-app") + `],"runnable":[{"target":"worker"}]}}`))
	require.NoError(t, err)
	require.Equal(t, []sdkmanifest.Runnable{{Target: "worker"}}, manifest.Runnables)
}

func TestManifestStructuralErrorsRemainFatal(t *testing.T) {
	for _, spec := range []string{
		`{"id":"example-app","apis":[]}`,
		`{"id":"example-app","apis":[],"server":null}`,
		`{"id":"example-app","apis":[],"server":"false"}`,
		`{"id":"example-app","apis":[],"sever":true}`,
		`{"id":"example-app","apis":[],"server":false,"runnables":[]}`,
	} {
		// Each document is otherwise a valid app plugin, so the structural error is the one reported.
		spec = strings.Replace(spec, `"apis":[]`, `"apis":[`+settingsAPIJSON("example-app")+`]`, 1)
		for _, partial := range []bool{false, true} {
			var opts []ManifestLoadOption
			if partial {
				opts = append(opts, WithPartialRoutes(func(ManifestRouteProblem) { t.Error("structural errors must not be reported as skipped routes") }))
			}
			m, err := ReadPluginManifest(strings.NewReader(`{"apiVersion":"app.grafana.app/v1alpha1","kind":"PluginManifest","spec":`+spec+`}`), opts...)
			require.Error(t, err, spec)
			require.Equal(t, sdkmanifest.PluginManifest{}, m)
		}
	}
	for _, server := range []string{"false", "true"} {
		m, err := ReadPluginManifest(strings.NewReader(`{"apiVersion":"app.grafana.app/v1alpha1","kind":"PluginManifest","metadata":{"name":"example"},"status":{},"spec":{"id":"example-app","apis":[` + settingsAPIJSON("example-app") + `],"server":` + server + `}}`))
		require.NoError(t, err)
		require.Equal(t, server == "true", m.Server)
	}
}

func TestNativeManifestRejectsLegacyDocuments(t *testing.T) {
	const valid = `{"apiVersion":"app.grafana.app/v1alpha1","kind":"PluginManifest","spec":{"id":"example-app","server":false,"apis":[{"apiVersion":"GROUP_VERSION","kind":"GROUP_KIND","spec":{"group":"example-app","versions":[]}}]}}`
	for _, kind := range []string{"AppManifest", "GroupDefinition"} {
		input := strings.NewReplacer("GROUP_VERSION", "app.grafana.app/v1alpha1", "GROUP_KIND", kind).Replace(valid)
		got, err := ReadPluginManifest(strings.NewReader(input))
		require.ErrorContains(t, err, `unknown object member name "apiVersion"`)
		require.Equal(t, sdkmanifest.PluginManifest{}, got)
	}
	for _, oldGroup := range []string{"plugins.grafana.app", "api.grafana.app"} {
		input := strings.ReplaceAll(valid, "app.grafana.app/v1alpha1", oldGroup+"/v1alpha1")
		got, err := ReadPluginManifest(strings.NewReader(input))
		require.ErrorContains(t, err, "unsupported PluginManifest apiVersion")
		require.Equal(t, sdkmanifest.PluginManifest{}, got)
	}
}

func TestManifestRejectsInvalidDeclarations(t *testing.T) {
	const source = `{"apiVersion":"app.grafana.app/v1alpha1","kind":"PluginManifest","spec":{
 "id":"test-datasource","server":true,"apis":[{
 "group":"test-datasource","versions":[{"name":"v1"}],
 "kinds":{"Widget":{"resource":"widgets","plural":"Widgets","versions":{"v1":{"schemas":{"Widget":{}}}}}}
 }]}}`
	for _, opts := range [][]ManifestLoadOption{nil, {WithPartialRoutes(func(ManifestRouteProblem) { t.Error("unexpected route omission") })}} {
		_, err := ReadPluginManifest(strings.NewReader(source), opts...)
		require.NoError(t, err)
		for _, tc := range []struct{ from, to, want string }{
			{`"name":"v1"`, `"name":"v1","kinds":[]`, "kinds"},
			{`"plural":`, `"namespaced":true,"plural":`, "namespaced"},
			{`"plural":`, `"userReadable":true,"plural":`, "userReadable"},
			{`"plural":`, `"scope":"Cluster","plural":`, "scope"},
			{`"plural":`, `"clusterScoped":true,"plural":`, "clusterScoped"},
			{`"plural":`, `"capabilities":{"selectableFields":[]},"plural":`, "selectableFields"},
			{`"plural":`, `"hooks":{"conversions":[{"engine":"plugin","from":"v1"}]},"plural":`, "from"},
			{`"schemas":`, `"resource":"widgets","schemas":`, "resource"},
			{`"schemas":{"Widget":{}}`, `"schemas":null`, "schemas"},
			{`"group":`, `"appName":"old","group":`, "appName"},
			{`"group":`, `"hooks":{},"group":`, "hooks"},
			{`"group":`, `"conversions":[],"group":`, "conversions"},
			{`"versions":[{"name":"v1"}],`, "", "versions must be an array"},
			{`"versions":[{"name":"v1"}]`, `"versions":null`, "versions must be an array"},
			{`"group":`, `"typo":true,"group":`, "typo"},
			{`{"name":"v1"}`, `{"name":"v1"},null`, "invalid API version"},
			{`"v1"`, `"next"`, "invalid API version"},
			{`"resource":"widgets",`, "", "no resource"},
			{`"plural":`, `"clusterScoped":{},"folderScoped":true,"plural":`, "folderScoped"},
			{`"plural":`, `"namingStrategy":{"mode":"legacy"},"plural":`, "unknown naming strategy"},
			{`"plural":`, `"namingStrategy":{"mode":"owner","owner":{"owners":["fake"]}},"plural":`, "unknown owner"},
			{`{"schemas":{"Widget":{}}}`, `null`, "schemas"},
			{`{"schemas":{"Widget":{}}}`, `{}`, "schemas"},
			{`"Widget":{}`, `"Widget":42`, "must be an object"},
			{`"schemas":`, `"health":{"details":{"components":{"schemas":{"HealthCheckDetails":{}}}}},"schemas":`, "HealthCheckDetails"},
			{`"schemas":`, `"secure":[{}],"schemas":`, "requires a key"},
			{`"schemas":`, `"secure":[{"key":"token"},{"key":"token"}],"schemas":`, "duplicate secure key"},
			{`"schemas":`, `"searchFields":[{"name":"id","type":"invalid"}],"schemas":`, "unknown search field type"},
			{`"schemas":`, `"searchFields":[{"name":"id","type":"string","capabilities":["invalid"]}],"schemas":`, "unknown search capability"},
		} {
			raw := strings.Replace(source, tc.from, tc.to, 1)
			_, err := ReadPluginManifest(strings.NewReader(raw), opts...)
			require.ErrorContains(t, err, tc.want, tc.to)
		}
	}
}

func TestReadPreferredVersion(t *testing.T) {
	const prefix = `{"apiVersion":"app.grafana.app/v1alpha1","kind":"PluginManifest","spec":{"id":"example-datasource","server":false,"apis":[{"group":"example-datasource","versions":`
	const suffix = `}]}}`
	for _, tc := range []struct{ versions, want string }{
		{`[{"name":"v10"},{"name":"v2"},{"name":"v20","served":false},{"name":"v30","rewrite":"v10"}]`, "v10"},
		{`[{"name":"v1"},{"name":"v2beta1"}]`, "v1"},
		{`[{"name":"v1","served":false}]`, ""},
	} {
		m, err := ReadPluginManifest(strings.NewReader(prefix + tc.versions + suffix))
		require.NoError(t, err)
		require.Equal(t, tc.want, m.APIs[0].PreferredVersion)
	}
	for _, version := range []string{"v01", "v1alpha01", "v1beta00"} {
		_, err := ReadPluginManifest(strings.NewReader(prefix + `[{"name":"` + version + `"}]` + suffix))
		require.ErrorContains(t, err, "invalid API version")
	}
}
