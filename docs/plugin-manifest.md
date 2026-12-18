# Plugin manifests

`plugin.api.json` describes the plugin and the API groups it owns. Its kind is
`PluginManifest`. Each group is a complete, independently versioned `AppManifest`
document, including its kinds, routes, roles and permissions.

```json
{
  "apiVersion": "plugins.grafana.app/v1alpha1",
  "kind": "PluginManifest",
  "spec": {
    "id": "example-app",
    "name": "Example",
    "version": "1.0.0",
    "server": true,
    "runnable": [],
    "apis": [
      {
        "apiVersion": "apps.grafana.app/v1alpha2",
        "kind": "AppManifest",
        "spec": {
          "appName": "example-app",
          "appDisplayName": "Example API",
          "group": "example.ext.grafana.app",
          "versions": [{"name": "v1", "served": true, "kinds": []}]
        }
      }
    ]
  }
}
```

The plugin ID is required. Name and plugin release version are optional.
`server` declares whether this plugin serves gRPC handlers. It must be true when
`RunOpts.Handlers` or `RegisterGRPCServices` is configured. Omitted `server` loads
as false; new documents should set it explicitly. With false, `all` runs only the
background tasks, without a gRPC server. With no tasks, the process completes.

`runnable` describes available background tasks, for example:

```json
"runnable": [{"target": "sync", "description": "Synchronize remote data."}]
```

These become `Manifest.Runnables` (`[]plugin.ManifestRunnable`). Each target must
match exactly one `RunOpts.Runnables` implementation's `Runnable.Target()`, and every
implementation must be declared. Names must be 1–15 lowercase letters, digits or
hyphens, starting and ending with a letter or digit. `all` and `none` are reserved.
The names are safe as filenames and labels. Optional descriptions explain what each task does.
`runnable` declares available tasks. Select tasks at launch, independently of configuration:

```go
plugin.Run(configure, plugin.WithTargets("sync"))
// Or, for an already constructed configuration:
opts.Run(plugin.WithTargets("sync"))
```

Without a launch option, `GF_APP_TARGET` selects targets and defaults to `all`.
`WithTargets()` explicitly selects all, ignoring the environment; when passed more
than once, the last selection wins.

`apis` is an array, which can be empty. Each group must equal the plugin ID
(for its settings API) or be a valid DNS subdomain ending in `.ext.grafana.app`.
Group names must be unique. Dependency groups in an AppManifest's permissions
are not owned groups and do not have this restriction.

Load the file explicitly during configuration:

```go
func configure() (plugin.RunOpts, error) {
    manifest, err := plugin.LoadManifest("plugin.api.json")
    if err != nil {
        return plugin.RunOpts{}, err
    }
    return plugin.RunOpts{Manifest: manifest}, nil // Add handlers and runners here.
}
```

For an embedded file, use `//go:embed plugin.api.json` on a `[]byte` variable,
then call `plugin.ReadManifest(bytes.NewReader(manifestJSON))`. The test app
uses this approach; `mage kinds` regenerates its embedded file.

Go code can construct `plugin.Manifest` directly. Its `APIs` is a slice of
`app.ManifestData`; generated manifests provide this through
`LocalManifest().ManifestData`. `Run` validates either form before starting
tracing, handlers or runners. It uses the ID and group names for authentication,
and every group's extra permissions for server readiness checks. It does not
load files implicitly or infer the ID from build info. Version and build-info
requests still return before configuration is constructed.

The loader converts versioned files into the runtime `plugin.Manifest` type.
Currently it accepts `plugins.grafana.app/v1alpha1` and embedded
`apps.grafana.app/v1alpha2` documents. Unsupported versions fail explicitly.
Future PluginManifest versions get their own CUE schema, generated types and
conversion; AppManifest versions evolve independently. The plugin's release
`spec.version` and each group's served API versions are separate from these
document format versions.

## Temporary migration from plugin.json

Only use this temporary migration helper while the plugin has no
`plugin.api.json`. Once that file exists, use `LoadManifest` or `ReadManifest`;
an invalid modern manifest is an error, not a reason to fall back to plugin.json.
The derivation helper accepts readers and cannot check files, so the caller
must enforce this precedence.

Legacy `backend` becomes `server`. Legacy files do not declare runnable tasks; add those explicitly.

Use `plugin.DeriveManifestFromPluginJSON(reader)` with an open file or embedded data, and pass the returned manifest to `RunOpts.Manifest`.
Only app plugins are supported.

Conversion declares the plugin ID as an API group with a `v0alpha1`
namespaced `app` resource of kind `Settings`. Its fixed name is `instance`,
its spec accepts arbitrary settings, and it supports secure values and health.
Backend plugins also get resource routes. Proxy routes retain their targets,
templates and method declarations. Unsupported path patterns and overlapping
patterns whose forwarding behavior cannot be preserved return errors.
Literal paths, named parameters and intermediate wildcards get explicit
trailing-slash aliases, so both forms are served without redirects or subtree
matching. Conversion probes the generated ServeMux patterns against the
supported legacy matching rules. Compatible wildcard and overlapping routes are
accepted; routes that change the upstream target or forwarded suffix fail.
Explicit HEAD declarations take precedence over GET fallback. OPTIONS operations
are retained in the published OpenAPI document.

A proxy host must call `routes.MatchProxyPath(route, request.URL.EscapedPath())`
after selecting a route, with a path relative to the API version. If it returns
false, return not found. Otherwise append its decoded suffix to the upstream
path. This preserves legacy wildcard behavior, including ignoring one trailing
slash and rejecting an empty tail. It does not perform the upstream request.

Legacy `iam.permissions` action/scope grants are preserved in
`plugin.Manifest.Permissions`. This representation is temporary and may be
replaced. Versioned PluginManifest files can declare the same grants in
`spec.permissions`. These grants are declarations for Grafana; they do not
become AppManifest kind permissions or SDK readiness checks. AppManifest is
unchanged. Other legacy UI metadata and role definitions are not converted.


When loading embedded AppManifest documents, the loader moves deprecated
version and kind routes into `OpenAPI.Paths` and clears the old route fields.
Existing OpenAPI paths are authoritative: when present, legacy routes and their
schemas are discarded. Otherwise, legacy schemas move into components, with
existing component schemas taking precedence. AppManifest types and their
standalone conversion remain unchanged.


## Additional APIs

Derivation reads only plugin.json. Append independently loaded or generated
AppManifest data to the result explicitly:

```go
manifest, err := plugin.DeriveManifestFromPluginJSON(pluginJSONReader)
if err != nil {
    return err
}
manifest.APIs = append(manifest.APIs, additionalAPI)
return manifest.Validate()
```

Here `additionalAPI` is an `app.ManifestData`. Group ownership and uniqueness
rules still apply. Derivation does not merge or override the generated settings
API with another AppManifest.

Loading is strict by default: errors return no usable manifest. AppManifest v1alpha1,
v0 PluginSchema files, plugin discovery and deployment metadata are not loaded.

## Partial route setup

Opt in when a running deployment should keep valid routes available despite route errors:

```go
manifest, err := plugin.LoadManifest("src/plugin.api.json",
    plugin.WithPartialRoutes(func(problem plugin.ManifestRouteProblem) {
        logging.DefaultLogger.Warn("Skipping manifest route", "problem", problem.Error())
    }))
if err != nil {
    return plugin.RunOpts{}, err
}
return plugin.RunOpts{Manifest: manifest, Handlers: handlers}, nil
```

`ReadManifest` and `DeriveManifestFromPluginJSON` accept the same option. The callback is
required. Problems identify the group, version, path, method (when only one operation is
omitted), and reason. Malformed path objects are omitted as a unit. Legacy diagnostics retain
original route indexes, and each accepted legacy declaration must preserve the remaining
routes' matching behavior. Modern routes remain authoritative even if all of them are omitted;
deprecated routes are not revived.

The returned manifest contains only accepted route declarations. Invalid JSON documents,
unsupported versions, plugin identity, kind/schema and role errors remain fatal and return no
manifest. `Run` still rejects server/handler and runnable/target mismatches. Diagnostics can be
reported before a later fatal error; the returned error always takes precedence.

Hosts generating served OpenAPI opt in separately with
`openapi.BuildOptions{ReportRouteProblem: func(problem routes.Problem) { ... }}`.
This also isolates host-specific route errors and unresolved route references; invalid shared
schemas remain fatal. Register routes from the accepted manifest/parser output and publish the
filtered OpenAPI document, not the original declarations. The SDK does not rewrite arbitrary
HTTP handlers supplied by a plugin.

Build preparation and `ValidatePluginJSON` remain strict. The devserver uses partial loading
and generation to show valid endpoints alongside a **Skipped routes** list with no Test buttons.
Files are never rewritten by partial loading.

## Keeping plugin.api.json current

Code generation keeps the APIs of the plugin's kinds in `plugin.api.json`:

```sh
mage generate:kinds
# Or, without a Magefile:
go tool grafana-plugin-sdk generate --source kinds --plugin-dir src
```

With `--plugin-dir`, `generate` writes each AppManifest it generates into `src/plugin.api.json`.
It replaces the API with the same group and adds a new group after the others. The rest of the
file stays as written, such as `spec.runnable`, `spec.permissions` and the settings API. When the
file is missing, `generate` creates it from plugin.json, as the build does. The result must load
and match plugin.json, or the file is left unchanged and `generate` fails. The file is written only
when it changes. `--plugin-dir` needs `definitions.genManifest: true` and the JSON encoding in
`kinds/config.cue`. `mage generate:kinds` passes `--plugin-dir src` for app plugins.

For now, `--plugin-dir` also copies the AppManifest to `src/app-sdk-manifest.json`, which Grafana
reads until it reads the APIs from `plugin.api.json`. Configs scaffolded by create-plugin already
write the AppManifest there (`definitions.path: "src"`, `manifestFileName:
"app-sdk-manifest.json"`), so nothing is copied. The file holds one AppManifest: when a run
generates several, it is not written. An existing file for another API group is an error.

Commit `plugin.api.json` with the generated code. To write AppManifest files generated elsewhere
into it, run:

```sh
grafana-plugin-sdk manifest --plugin-dir src --update \
  --app-manifest path/to/app-manifest.json
```

The same step is available as `tools/v3/manifest.Update(pluginDir, appManifestFiles...)`.

## Build-time preparation

For app plugins, the Mage backend build targets prepare
`src/plugin.api.json` before compiling (or use `Config.PluginJSONPath`).
An existing file is loaded and checked against plugin.json, without rewriting
it. Invalid or incompatible files fail the build; they never trigger derivation.

When the file is absent, the build derives the settings API from plugin.json,
appends any files explicitly listed in `Config.AppManifestFiles`, validates the
result, and publishes plugin.api.json atomically. Existing app-sdk-manifest.json
files are kept. Their generation remains the responsibility of the existing
codegen step; run it before manifest preparation.

Other build systems, including frontend-only builds, can run:

```sh
grafana-plugin-sdk manifest --plugin-dir src \
  --app-manifest src/app-sdk-manifest.json
```

Omit `--app-manifest` when no additional AppManifest exists, or repeat it for
multiple APIs. These inputs are used only on first creation. Once plugin.api.json
exists, builds only validate it; code generation keeps it current (see
[above](#keeping-pluginapijson-current)).

The same step is available as
`tools/v3/manifest.Ensure(pluginDir, appManifestFiles...)`.
Schedule it before frontend packaging so both JSON files are bundled.

`Manifest.ValidatePluginJSON(reader)` checks app identity, legacy IAM grants,
the settings API, and required route shapes and methods (including HEAD fallback).
Additional APIs and routes are allowed. Added routes intersecting legacy routes
must retain their proxy configuration, authorization checks and forwarded suffix.
The comparison is conservative: replacing a legacy route with differently shaped
routes is not accepted merely because sampled requests happen to match.
Other plugin.json metadata, including UI fields and executable information, is
not represented by this compatibility check.

Manifest structure is checked before startup. `spec.server` must be an explicit
boolean; omission and `null` are errors. Unknown PluginManifest fields are errors,
including misspelled runnable fields. Standard `metadata` and `status` are accepted.
Embedded AppManifest specs keep their existing decoding behavior. Partial route
loading does not relax these structural checks.
