package migrate

import (
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Calls to Grafana's legacy HTTP API, and the identity headers Grafana sent v0 plugins, found in
// the string literals of the plugin's Go code.

// callGrafana is how a v3 plugin calls Grafana.
const callGrafana = "Call Grafana with `grafanaclient`, passing the request's context, and declare the grant in the manifest's `access`: " +
	"`kinds` for a call the plugin makes as itself, `delegated` for one it makes for its caller."

// legacyAPI is what a v3 plugin uses in place of Grafana's legacy /api/ paths.
const legacyAPI = "Legacy `/api/` paths work only on a server that serves them. "

// grafanaAPITargets are the legacy API paths whose /apis/ equivalent is known, by first segment.
var grafanaAPITargets = map[string]string{
	"folders":         "`/apis/folder.grafana.app/`",
	"dashboards":      "`/apis/dashboard.grafana.app/`",
	"search":          "the search of `/apis/dashboard.grafana.app/`",
	"datasources":     "the data source's group, `/apis/<type>.datasource.grafana.app/`",
	"teams":           "`/apis/iam.grafana.app/`",
	"users":           "`/apis/iam.grafana.app/`",
	"serviceaccounts": "`/apis/iam.grafana.app/`",
}

// grafanaAPIOther are the other first segments of Grafana's legacy API paths. A literal that starts
// with /api/ and another segment is left alone: it is more likely the path of another service.
var grafanaAPIOther = []string{
	"access-control", "admin", "alertmanager", "alerts", "annotations", "auth", "frontend", "gnet",
	"library-elements", "live", "org", "orgs", "playlists", "plugin-proxy", "prometheus", "query-history",
	"recording-rules", "ruler", "short-urls", "snapshots", "v1/ngalert", "v1/provisioning",
}

// grafanaAPIPath matches a Grafana API path at the start of a string literal, or after a format
// verb or a template for Grafana's URL: "/api/folders", "api/folders", "%s/api/folders". A URL
// with a host is left alone: it names the host it calls.
var grafanaAPIPath = regexp.MustCompile(`^(?:%[sv]|\{\{?[^}]*\}\}?)?/?api/([a-z][a-z0-9-]*)(?:/([a-z][a-z0-9-]*))?(?:[/?#]|$)`)

// grafanaHeaders are the identity headers Grafana sent v0 plugins, and what replaces each in v3.
var grafanaHeaders = map[string]string{
	"X-Grafana-Id": "v3 needs no ID token: the SDK verifies each request's caller before the handler runs, " +
		"and the handler reads it with `types.AuthInfoFrom(ctx)`. To call a service for the caller, use delegation: " +
		"`grafanaclient` for Grafana's APIs, or a client wrapped with `auth.NewTransportWrapper` for another service, " +
		"exchanges the caller's token, and the manifest's `access.delegated` declares the grants. " +
		"Remove the code that reads, verifies or forwards the header.",
	"X-Grafana-User": "The caller is `types.AuthInfoFrom(ctx)`, which the SDK sets after verifying the request's token. " +
		"Remove the code that reads or forwards the header.",
	"X-Grafana-Org-Id": "Removed: the request's namespace names the tenant (`auth.RequestNamespace(ctx)`), " +
		"and `grafanaclient` puts it in `/namespaces/{namespace}/` paths. Remove the code that reads or forwards the header.",
}

// literalRule returns the rule for a string literal in a Go file: a path of Grafana's legacy API,
// or one of the identity headers Grafana sent v0 plugins. The rule's name is the report's. Tests are
// left alone: the code they test has the literals.
func literalRule(file, lit string) (Rule, bool) {
	if strings.HasSuffix(file, "_test.go") {
		return Rule{}, false
	}
	s, err := strconv.Unquote(lit)
	if err != nil {
		return Rule{}, false
	}
	if note, ok := grafanaHeaders[http.CanonicalHeaderKey(s)]; ok {
		return Rule{Name: "`" + http.CanonicalHeaderKey(s) + "` header", Action: ActionManual, Note: note, Guide: v0Guide + "#where-things-moved"}, true
	}
	m := grafanaAPIPath.FindStringSubmatch(s)
	if m == nil {
		return Rule{}, false
	}
	first, second := m[1], m[2]
	name := "/api/" + first
	note := ""
	switch {
	case first == "signing-keys":
		note = "Remove the key fetch and the token checks: call Grafana with `grafanaclient`, which gets the caller's or the plugin's token " +
			"for each call, so the plugin manages no keys. The SDK verifies each request's caller before the handler runs, " +
			"and the handler reads it with `types.AuthInfoFrom(ctx)`."
	case first == "user":
		note = "No call is needed: the caller is `types.AuthInfoFrom(ctx)`, which the SDK sets after verifying the request's token."
	case first == "plugins":
		note = legacyAPI + "For the plugin's own settings, read the settings object the request carries (`GetResource()`), " +
			"or call its `Settings` kind under `/apis/<plugin id>/`. For another plugin's API, call its group under `/apis/`. " + callGrafana
	case first == "ds" && second != "query":
		return Rule{}, false
	case first == "ds":
		note = legacyAPI + "Run the queries with `queryclient`, made from the plugin's `grafanaclient` in `Configure`: " +
			"`Query` sends the same request to `datasource.grafana.app` and returns a `backend.QueryDataResponse`. " +
			"Pass the request's context, so the queries run as the caller."
	case grafanaAPITargets[first] != "":
		note = legacyAPI + "Call " + grafanaAPITargets[first] + " instead. " + callGrafana
	default:
		if first == "v1" && second != "" {
			name += "/" + second
		}
		if !isGrafanaAPI(strings.TrimPrefix(name, "/api/")) {
			return Rule{}, false
		}
		note = legacyAPI + "Move the call to its `/apis/` equivalent, or report it if there is none yet. " + callGrafana
	}
	if first == "ds" {
		name = "/api/ds/query"
	}
	return Rule{Name: "`" + name + "` (Grafana API)", Action: ActionManual, Note: note, Guide: v0Guide + "#calls-to-grafana"}, true
}

// isGrafanaAPI reports whether a first segment, or v1 and its second, is one of Grafana's legacy
// API paths with no known /apis/ equivalent.
func isGrafanaAPI(segment string) bool {
	return slices.Contains(grafanaAPIOther, segment)
}
