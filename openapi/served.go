package openapi

import (
	"embed"
	"encoding/json/v2"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/util/validation"
	"k8s.io/kube-openapi/pkg/common"
	"k8s.io/kube-openapi/pkg/spec3"
	"k8s.io/kube-openapi/pkg/validation/spec"

	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/manifestutil"
	sdkmanifest "github.com/grafana/grafana-plugin-sdk-go/v3/manifest"
	"github.com/grafana/grafana-plugin-sdk-go/v3/routes"
)

//go:embed contracts/contracts.json contracts/app-settings.json contracts/datasource-settings.json
var servedContracts embed.FS

type routeContract struct {
	Paths   map[string]*spec3.Path  `json:"paths"`
	Schemas map[string]*spec.Schema `json:"schemas"`
	List    *spec.Schema            `json:"list"`
}

// BuildOptions describes the host and plugin metadata published in a served document.
// BuildVersion is Grafana's version, not the plugin's API version.
type BuildOptions struct {
	// ReportRouteProblem enables partial route setup. Invalid custom routes or
	// methods are omitted and reported. Nil keeps strict, all-or-nothing builds.
	// Invalid kind schemas or shared components remain fatal.
	ReportRouteProblem func(routes.Problem)
	PluginID           string
	PluginVersion      string
	PluginBuildTime    int64
	Description        string
	BuildVersion       string
}

// ServedVersions lists served versions, with the preferred version first.
func ServedVersions(manifest *sdkmanifest.GroupDefinition) []string {
	if manifest == nil {
		return nil
	}
	var versions []string
	for _, v := range manifest.Versions {
		if v.Served {
			versions = append(versions, v.Name)
		}
	}
	if i := slices.Index(versions, manifest.PreferredVersion); i > 0 {
		copy(versions[1:i+1], versions[:i])
		versions[0] = manifest.PreferredVersion
	}
	return versions
}

// Build renders a self-contained OpenAPI v3 document for one served manifest version.
// An empty version selects the preferred served version. Built-in endpoints follow
// Grafana's offline exporter: eligible search, trash, hybrid and list-keys routes
// are included regardless of deployment feature flags. No server is started.
// The input manifest is not modified.
func Build(manifest *sdkmanifest.GroupDefinition, version string, opts BuildOptions) (*spec3.OpenAPI, error) {
	if err := validateServedManifest(manifest); err != nil {
		return nil, err
	}
	versions := ServedVersions(manifest)
	if len(versions) == 0 {
		return nil, fmt.Errorf("manifest has no served versions")
	}
	if version == "" {
		version = versions[0]
	}
	if !slices.Contains(versions, version) {
		return nil, fmt.Errorf("manifest does not serve version %q", version)
	}
	var v sdkmanifest.VersionDefinition
	for _, candidate := range manifest.Versions {
		if candidate.Name == version {
			v = candidate
			break
		}
	}
	paths, err := v.ResolvedPaths(manifest.Kinds)
	if err != nil {
		return nil, err
	}
	v.OpenAPI.Paths = paths
	// Check IDs before the JSON copy can omit an empty operation.
	if err := checkOperationIDs(&v, opts.ReportRouteProblem); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	v = sdkmanifest.VersionDefinition{}
	if err = json.Unmarshal(raw, &v); err != nil {
		return nil, err
	}
	raw, err = servedContracts.ReadFile("contracts/contracts.json")
	if err != nil {
		return nil, err
	}
	var contracts map[string]routeContract
	if err = json.Unmarshal(raw, &contracts); err != nil {
		return nil, err
	}
	info := map[string]any{"id": opts.PluginID}
	if opts.PluginVersion != "" {
		info["version"] = opts.PluginVersion
	}
	if opts.PluginBuildTime > 0 {
		info["build"] = opts.PluginBuildTime
	}
	doc := &spec3.OpenAPI{Version: "3.0.0", Info: &spec.Info{
		Title: manifest.Group + "/" + version, Version: opts.BuildVersion, Description: opts.Description,
	}, Paths: &spec3.Paths{Paths: map[string]*spec3.Path{}}, Components: &spec3.Components{Schemas: map[string]*spec.Schema{}}}
	doc.Info.AddExtension("x-grafana-plugin", info)
	root := "/apis/" + manifest.Group + "/" + version
	kinds := manifest.KindNamesForVersion(version)
	if slices.ContainsFunc(kinds, func(name string) bool { return !isPluginSettings(name, manifest.Kinds[name]) }) {
		maps.Copy(doc.Components.Schemas, contracts["cluster"].Schemas)
		doc.Paths.Paths[root+"/"] = contracts["cluster"].Paths["/"]
	}
	for _, kindName := range kinds {
		kind := manifest.Kinds[kindName]
		gvk := schema.GroupVersionKind{Group: manifest.Group, Version: version, Kind: kindName}
		if isAppSettings(kindName, kind) {
			continue
		}
		if isDataSource(kindName, kind) {
			if err := addPluginSettings(doc, root, gvk, kind); err != nil {
				return nil, err
			}
		} else if err := addKind(doc, root, gvk, kind, contracts); err != nil {
			return nil, err
		}
		if err := addKindHealth(doc, root, gvk, kind); err != nil {
			return nil, err
		}
	}

	for name, s := range v.OpenAPI.Components.Schemas {
		doc.Components.Schemas[name] = &s
	}
	// Route components can override kind schemas. The app settings contract
	// owns its schemas, so apply it after the route components.
	for _, kindName := range kinds {
		kind := manifest.Kinds[kindName]
		gvk := schema.GroupVersionKind{Group: manifest.Group, Version: version, Kind: kindName}
		if !isAppSettings(kindName, kind) {
			continue
		}
		if err := addPluginSettings(doc, root, gvk, kind); err != nil {
			return nil, err
		}
		if err := addKindHealth(doc, root, gvk, kind); err != nil {
			return nil, err
		}
	}
	doc.Components.Responses = v.OpenAPI.Components.Responses
	doc.Components.Examples = v.OpenAPI.Components.Examples
	// Install query components after route schemas so collisions are visible.
	dataSource := manifest.Kinds["DataSource"]
	gvk := schema.GroupVersionKind{Group: manifest.Group, Version: version, Kind: "DataSource"}
	if err := addDataSourceQuery(doc, root, gvk, dataSource); err != nil {
		return nil, err
	}
	if err := addCustomRoutesPartial(doc, root, v, withoutKindRoutes(manifest.Kinds, version), opts.ReportRouteProblem); err != nil {
		return nil, err
	}
	if err := validateServedDocument(doc, root, dataSource, version); err != nil {
		return nil, err
	}
	return doc, nil
}

func validateServedDocument(doc *spec3.OpenAPI, root string, dataSource sdkmanifest.KindDefinition, version string) error {
	resolved, err := resolveDocument(doc)
	if err != nil {
		return err
	}
	return validateQueryRequest(resolved, root, dataSource, version)
}

func resolveDocument(doc *spec3.OpenAPI) (*openapi3.T, error) {
	raw, err := json.Marshal(doc)
	if err != nil {
		return nil, err
	}
	resolved, err := openapi3.NewLoader().LoadFromData(raw)
	if err != nil {
		return nil, fmt.Errorf("resolve served OpenAPI references: %w", err)
	}
	return resolved, nil
}

// Parsing the resolved paths still requires kind metadata for mounting.
// Omit the selected version's relative paths to avoid registering them twice.
func withoutKindRoutes(kinds map[string]sdkmanifest.KindDefinition, version string) map[string]sdkmanifest.KindDefinition {
	defs := maps.Clone(kinds)
	for name, kind := range defs {
		entry := kind.Versions[version]
		if len(entry.Routes) == 0 {
			continue
		}
		kind.Versions = maps.Clone(kind.Versions)
		entry.Routes = nil
		kind.Versions[version] = entry
		defs[name] = kind
	}
	return defs
}

func checkOperationIDs(v *sdkmanifest.VersionDefinition, report func(routes.Problem)) error {
	for _, path := range slices.Sorted(maps.Keys(v.OpenAPI.Paths)) {
		props := v.OpenAPI.Paths[path]
		changed := false
		slots := manifestutil.OperationSlots(&props)
		for _, method := range slices.Sorted(maps.Keys(slots)) {
			if op := *slots[method]; op == nil || strings.TrimSpace(op.OperationId) != "" {
				continue
			}
			problem := routes.Problem{Version: v.Name, Path: path, Method: method, Reason: "custom route must declare an operationId"}
			if report == nil {
				return problem
			}
			report(problem)
			*slots[method] = nil
			changed = true
		}
		if !changed {
			continue
		}
		if len(routes.Operations(&props)) == 0 {
			delete(v.OpenAPI.Paths, path)
		} else {
			v.OpenAPI.Paths[path] = props
		}
	}
	return nil
}

// reservedKinds are the kind names that Grafana's API server registers in every group version
// of a plugin's API, or looks up by name alone: Kubernetes' watch event, options and unversioned
// types, and Grafana's options for custom routes. A kind cannot take one of these names. The
// two that end in List are the list types of two others.
var reservedKinds = map[string]bool{
	"WatchEvent": true, "ListOptions": true, "GetOptions": true, "DeleteOptions": true,
	"CreateOptions": true, "UpdateOptions": true, "PatchOptions": true,
	"Status": true, "APIVersions": true, "APIGroupList": true, "APIGroup": true, "APIResourceList": true,
	"PartialObjectMetadata": true, "PartialObjectMetadataList": true,
	"ResourceCallOptions": true,
}

// settingsGroup reports whether group can hold the plugin's Settings: the group named by the
// plugin ID, not an external group or the plugin's .datasource.grafana.app group.
func settingsGroup(group string) bool {
	return !manifestutil.ExternalGroup(group) && !strings.HasSuffix(group, ".datasource.grafana.app")
}

// validateKindNames checks the names of the kinds that the versions declare against
// reservedKinds, and against the list type each kind registers as <Kind>List. Grafana registers
// every kind of a group in one internal version too, so the names are checked across versions.
func validateKindNames(manifest *sdkmanifest.GroupDefinition) error {
	names := map[string]bool{}
	for _, v := range manifest.Versions {
		for _, name := range manifest.KindNamesForVersion(v.Name) {
			names[name] = true
		}
	}
	for _, name := range slices.Sorted(maps.Keys(names)) {
		if reservedKinds[name] {
			return fmt.Errorf("kind %s: Grafana's API server registers a type named %s in every group", name, name)
		}
		if list := name + "List"; names[list] {
			return fmt.Errorf("kind %s: its list type %s is also a kind", name, list)
		}
	}
	return nil
}

func validateServedManifest(manifest *sdkmanifest.GroupDefinition) error {
	if manifest == nil {
		return fmt.Errorf("manifest is required")
	}
	if err := manifest.Validate(); err != nil {
		return err
	}
	if problems := validation.IsDNS1123Subdomain(manifest.Group); len(problems) > 0 {
		return fmt.Errorf("invalid manifest group %q: %s", manifest.Group, strings.Join(problems, "; "))
	}
	seen := map[string]bool{}
	for _, v := range manifest.Versions {
		if problems := validation.IsDNS1035Label(v.Name); len(problems) > 0 {
			return fmt.Errorf("invalid version %q: %s", v.Name, strings.Join(problems, "; "))
		}
		if seen[v.Name] {
			return fmt.Errorf("version %q is declared more than once", v.Name)
		}
		seen[v.Name] = true
		for _, kindName := range manifest.KindNamesForVersion(v.Name) {
			kind := manifest.Kinds[kindName]
			if kind.Resource == "app" && (!isAppSettings(kindName, kind) || kind.ClusterScoped != nil) {
				return fmt.Errorf("resource app must declare namespaced kind Settings")
			}
			if kind.Resource == "app" && !settingsGroup(manifest.Group) {
				return fmt.Errorf("resource app is the plugin's Settings, in the group named by the plugin ID, not in group %s", manifest.Group)
			}
			if isDataSource(kindName, kind) && kind.ClusterScoped != nil {
				return fmt.Errorf("DataSource settings must be namespaced")
			}
			if kindName == "" {
				return fmt.Errorf("version %q has an unnamed kind", v.Name)
			}
		}
	}
	return validateKindNames(manifest)
}

func addKind(doc *spec3.OpenAPI, root string, gvk schema.GroupVersionKind, kind sdkmanifest.KindDefinition, contracts map[string]routeContract) error {
	group, version := gvk.Group, gvk.Version
	entry := kind.Versions[version]
	defs, err := KubeDefinitions(entry.SchemaOrDefault(gvk.Kind), gvk, func(name string) spec.Ref {
		return spec.MustCreateRef("#/components/schemas/" + name)
	}, group+"."+version, entry.SecureValues...)
	if err != nil {
		return fmt.Errorf("kind %s: %w", gvk.Kind, err)
	}
	for name, def := range defs {
		s := def.Schema
		doc.Components.Schemas[name] = &s
	}
	name := group + "." + version + "." + gvk.Kind
	s := defs[name].Schema
	s.AddExtension("x-kubernetes-group-version-kind", []any{map[string]any{"group": group, "version": version, "kind": gvk.Kind}})
	doc.Components.Schemas[name] = &s
	variant := "namespaced"
	if kind.ClusterScoped != nil {
		variant = "cluster"
	}
	if group == "dashboard.grafana.app" && kind.Resource == "dashboards" && kind.ClusterScoped == nil {
		variant = "dashboard"
	}
	contract := contracts[variant]
	// Rewrite versioned built-in operation IDs before inserting the kind name.
	for _, path := range contract.Paths {
		for _, op := range routes.Operations(&path.PathProps) {
			if prefix, ok := strings.CutSuffix(op.OperationId, "V1"); ok {
				op.OperationId = prefix + strings.ToUpper(version[:1]) + version[1:]
			}
		}
	}
	raw, err := json.Marshal(contract)
	if err != nil {
		return err
	}
	templateGroup, templateKind, templateResource := "contract.grafana.app", "Contract", "contracts"
	if variant == "dashboard" {
		templateGroup, templateKind, templateResource = "dashboard.grafana.app", "Dashboard", "dashboards"
	}
	// Only the generated contract is substituted; user schemas and custom routes never are.
	raw = []byte(strings.NewReplacer(templateGroup+".v1.", group+"."+version+".", templateGroup+"/v1", group+"/"+version, templateGroup, group, templateResource, kind.Resource, templateKind, gvk.Kind).Replace(string(raw)))
	contract = routeContract{}
	if err = json.Unmarshal(raw, &contract); err != nil {
		return err
	}
	contract.List.AddExtension("x-kubernetes-group-version-kind", []any{map[string]any{"group": group, "version": version, "kind": gvk.Kind + "List"}})
	doc.Components.Schemas[name+"List"] = contract.List
	return addKindPaths(doc, root, gvk, kind, contract, defs)
}

func addKindPaths(doc *spec3.OpenAPI, root string, gvk schema.GroupVersionKind, kind sdkmanifest.KindDefinition, contract routeContract, defs map[string]common.OpenAPIDefinition) error {
	group, version := gvk.Group, gvk.Version
	name := group + "." + version + "." + gvk.Kind
	s := defs[name].Schema
	_, hasStatus := s.Properties["status"]
	for path, p := range contract.Paths {
		if !servesKindPath(path, kind, hasStatus) {
			continue
		}
		for _, op := range routes.Operations(&p.PathProps) {
			if gvk, ok := op.Extensions["x-kubernetes-group-version-kind"].(map[string]any); ok {
				gvk["group"], gvk["version"] = group, version
			}
			if strings.ContainsAny(gvk.Kind[:1], "AEIOUaeiou") {
				op.Description = strings.ReplaceAll(op.Description, " a "+gvk.Kind, " an "+gvk.Kind)
			}
		}
		if p.Post != nil && path == resourcePath(kind) {
			example := map[string]any{"apiVersion": group + "/" + version, "kind": gvk.Kind, "metadata": map[string]any{"generateName": "x"}}
			if kind.ClusterScoped == nil && (kind.FolderScoped == nil || *kind.FolderScoped) {
				example["metadata"].(map[string]any)["annotations"] = map[string]any{"grafana.app/folder": "{folder-name}"}
			}
			operation := operationInfo{defs: defs, name: name}
			if prop := operation.specProperty(); prop != nil {
				example["spec"] = operation.exampleValue(prop, map[string]bool{}, "spec")
			}
			for _, media := range p.Post.RequestBody.Content {
				media.Example = example
			}
		}
		doc.Paths.Paths[root+path] = p
		if err := addReferencedSchemas(p, contract.Schemas, doc.Components.Schemas); err != nil {
			return err
		}
	}
	return nil
}

func servesKindPath(path string, kind sdkmanifest.KindDefinition, hasStatus bool) bool {
	switch {
	case path == "/":
		return false
	case strings.HasSuffix(path, "/{name}/status"):
		return hasStatus
	case strings.HasSuffix(path, "/search"):
		return kind.Capabilities.HasSearchEndpoint()
	case strings.HasSuffix(path, "/search/hybrid"):
		return kind.Capabilities.HasHybridEndpoint()
	case strings.HasSuffix(path, "/trash"):
		return kind.Capabilities.HasTrashEndpoint()
	case strings.HasSuffix(path, "/list-keys"):
		return kind.Capabilities.HasListKeysEndpoint()
	default:
		return true
	}
}

func resourcePath(kind sdkmanifest.KindDefinition) string {
	if kind.ClusterScoped != nil {
		return "/" + kind.Resource
	}
	return "/namespaces/{namespace}/" + kind.Resource
}

func addReferencedSchemas(value any, source, target map[string]*spec.Schema) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	var tree any
	if err = json.Unmarshal(raw, &tree); err != nil {
		return err
	}
	var visit func(any) error
	visit = func(value any) error {
		switch node := value.(type) {
		case map[string]any:
			if ref, ok := node["$ref"].(string); ok && strings.HasPrefix(ref, "#/components/schemas/") {
				name := strings.TrimPrefix(ref, "#/components/schemas/")
				if _, exists := target[name]; !exists && source[name] != nil {
					target[name] = source[name]
					if err := addReferencedSchemas(source[name], source, target); err != nil {
						return err
					}
				}
			}
			for _, child := range node {
				if err := visit(child); err != nil {
					return err
				}
			}
		case []any:
			for _, child := range node {
				if err := visit(child); err != nil {
					return err
				}
			}
		}
		return nil
	}
	return visit(tree)
}

// withoutAnyMethodCopies returns props without the operations that a GET operation declaring
// routes.ExtensionAnyMethod answers for other methods: the document publishes the GET
// operation alone.
func withoutAnyMethodCopies(props spec3.PathProps) spec3.PathProps {
	if !routes.IsAnyMethod(props.Get) {
		return props
	}
	for _, slot := range []**spec3.Operation{&props.Head, &props.Post, &props.Put, &props.Patch, &props.Delete, &props.Options, &props.Trace} {
		if routes.IsAnyMethod(*slot) {
			*slot = nil
		}
	}
	return props
}

func checkSubresource(route routes.Route, version string, existing *spec3.Path) error {
	if route.Kind == nil {
		return nil
	}
	entry := route.Kind.Versions[version]
	switch route.Subresource {
	case "query":
		if entry.Query != nil {
			return fmt.Errorf("custom route conflicts with the DataSource query endpoint")
		}
	case "health":
		if entry.Health != nil || existing != nil {
			return fmt.Errorf("health for %s is served by diagnostics, not a custom route", route.KindName)
		}
	}
	return nil
}

func addCustomRoutes(doc *spec3.OpenAPI, root string, v sdkmanifest.VersionDefinition, defs map[string]sdkmanifest.KindDefinition) error {
	parsed, problems := parseCustomRoutes(v, defs)
	if len(problems) > 0 {
		return fmt.Errorf("invalid custom route: %w", problems[0])
	}
	for _, route := range parsed {
		props := withoutAnyMethodCopies(route.Operations)
		settings := route.Kind != nil && isAppSettings(route.KindName, *route.Kind)
		if settings {
			route.SpecPath = strings.Replace(route.SpecPath, "app/{name}/", "app/instance/", 1)
			props.Parameters = withoutNameParameter(props.Parameters)
			addSettingsPathParameters(route.SpecPath, &props)
			if strings.HasPrefix(route.Subresource, "resources/") {
				// A backend can declare both /resources and a catch-all under it.
				base := root + "/namespaces/{namespace}/app/instance/resources"
				if p := doc.Paths.Paths[base]; p != nil && p.Get != nil && p.Get.OperationId == "getSettingsResources" {
					delete(doc.Paths.Paths, base)
				}
			}
		}
		if err := checkSubresource(route, v.Name, doc.Paths.Paths[root+"/"+route.SpecPath]); err != nil {
			return err
		}
		if route.Kind != nil && isDataSource(route.KindName, *route.Kind) && strings.HasPrefix(route.Subresource, "resources/") {
			delete(doc.Paths.Paths, root+resourcePath(*route.Kind)+"/{name}/resources")
		}
		for _, op := range routes.Operations(&props) {
			if _, proxy := op.Extensions[routes.ExtensionProxy]; proxy {
				if (route.Kind == nil || !isPluginSettings(route.KindName, *route.Kind)) || (route.Subresource != "proxy" && !strings.HasPrefix(route.Subresource, "proxy/")) {
					return fmt.Errorf("proxy declarations are only supported below a plugin settings proxy subresource")
				}
				// Publish the Grafana Router route contract without upstream configuration.
				// This does not register a backend RouteHandler route.
				delete(op.Extensions, routes.ExtensionProxy)
			}
			var params []*spec3.Parameter
			if route.Namespaced {
				params = append(params, &spec3.Parameter{Name: "namespace", In: "path", Required: true, Example: "default", Description: "workspace", Schema: spec.StringProperty()})
			}
			if route.Kind != nil {
				op.Tags = []string{route.KindName}
				if settings {
					op.Parameters = withoutNameParameter(op.Parameters)
				} else {
					params = append(params, &spec3.Parameter{Name: "name", In: "path", Required: true, Description: "name of the parent resource", Schema: spec.StringProperty()})
				}
			}
			for _, p := range params {
				if !slices.ContainsFunc(op.Parameters, func(x *spec3.Parameter) bool { return x != nil && x.Name == p.Name && x.In == "path" }) {
					op.Parameters = append(op.Parameters, p)
				}
			}
		}
		doc.Paths.Paths[root+"/"+route.SpecPath] = &spec3.Path{PathProps: props}
	}
	return nil
}

func parseCustomRoutes(v sdkmanifest.VersionDefinition, defs map[string]sdkmanifest.KindDefinition) ([]routes.Route, []routes.Problem) {
	group := sdkmanifest.GroupDefinition{Versions: []sdkmanifest.VersionDefinition{v}, Kinds: defs}
	return routes.Parse(group, v.Name, routes.Options{ReservedResources: []string{"app"}, UnservedMethods: []string{http.MethodTrace}})
}
