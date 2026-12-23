package migrate

import (
	"strconv"
	"testing"
)

func TestLiteralRule(t *testing.T) {
	for _, tc := range []struct {
		lit, name string // name is "" when the literal is not matched
	}{
		{"/api/folders", "`/api/folders` (Grafana API)"},
		{"api/datasources", "`/api/datasources` (Grafana API)"},
		{"%s/api/dashboards/uid/%s", "`/api/dashboards` (Grafana API)"},
		{"/api/search?type=dash-db", "`/api/search` (Grafana API)"},
		{"https://slack.com/api/auth.test", ""},
		{"/api/auth.test", ""},
		{"{{ .URL }}/api/teams/search", "`/api/teams` (Grafana API)"},
		{"/api/ds/query", "`/api/ds/query` (Grafana API)"},
		{"/api/ds/other", ""},
		{"/api/signing-keys/keys", "`/api/signing-keys` (Grafana API)"},
		{"/api/user", "`/api/user` (Grafana API)"},
		{"/api/plugins/example-app/settings", "`/api/plugins` (Grafana API)"},
		{"/api/annotations", "`/api/annotations` (Grafana API)"},
		{"/api/v1/provisioning/alert-rules", "`/api/v1/provisioning` (Grafana API)"},
		{"X-Grafana-Id", "`X-Grafana-Id` header"},
		{"x-grafana-org-id", "`X-Grafana-Org-Id` header"},
		// Other services' paths, and paths that do not start the literal.
		{"/api/v1/query", ""},
		{"/api/projects", ""},
		{"github.com/example/api/folders", ""},
		{"/apis/folder.grafana.app/v1beta1", ""},
		{"folders", ""},
	} {
		r, ok := literalRule("pkg/plugin/grafana.go", strconv.Quote(tc.lit))
		if !ok {
			r.Name = ""
		}
		if r.Name != tc.name {
			t.Errorf("%q: got %q, want %q", tc.lit, r.Name, tc.name)
		}
		if ok && (r.Action != ActionManual || r.Note == "") {
			t.Errorf("%q: got action %q and note %q", tc.lit, r.Action, r.Note)
		}
	}
	if _, ok := literalRule("pkg/plugin/grafana_test.go", strconv.Quote("/api/folders")); ok {
		t.Error("a test file's literal matched")
	}
}
