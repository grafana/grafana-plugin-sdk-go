# Why v3

v3 is the plugin SDK built around how Grafana runs plugins now: one process serves many tenants, and
a plugin's API is a set of versioned kinds. It keeps what works in v0, and replaces what seven years
of compatible changes left side by side.

v0 keeps shipping from `main`. Plugins move when they are ready. The work is tracked in
[the plan](specs/v3-plan.md); porting is in [docs/migrating](migrating/README.md).

## Written for multi-tenant deployments

v0 was designed when a plugin served one Grafana instance. Tenancy was added later, on top:
`PluginContext` carries an `OrgID`, the instance manager caches by data source UID and update time,
`GrafanaConfig` arrives with every request, and a tenant ID middleware puts the tenant in the
context.

v3 starts from one process serving many tenants:

- A request names its tenant by namespace. v3 requests have no `PluginContext` and no `OrgID`.
- Plugin ID and version are known at startup, not sent with each call.
- `plugin.Run(Configure)` loads [process settings](configuration.md) from defaults, INI,
  environment variables and command-line properties. Declare application fields in CUE or Go.
  The SDK applies shared settings automatically.
- Per-tenant settings are versioned objects passed with the request, and per-tenant state is keyed by
  namespace and settings object.

## Versioned APIs are the native model

In v0, a plugin's own API is whatever its `CallResource` handler accepts: a path and a body.
Versioning is left to each plugin. grafana-app-sdk added kinds, manifests and versions, but as a
separate SDK built on the Kubernetes operator model.

In v3, a plugin describes its API as kinds in an AppManifest (v1alpha2), with an OpenAPI schema for
each version. Codegen writes the Go and TypeScript types. Grafana sends admission, conversion and
route calls over `grafana.plugin.v3`, keyed by API version, and the plugin handles them as the
generated types. App and data source settings are kinds too.

## No middleware madness

v0 wraps each handler in a chain: tenant ID, logger, tracing, metrics, error source, chunked
responses, header forwarding, HAR capture and alert forwarding, after the wrappers Grafana adds. A plugin cannot tell
which layers ran or where a value came from, and adding one method touches a dozen files.

In v3, handlers take and return the generated protobuf messages, with no conversion layer and no
handler middleware chain. Cross-cutting work is a few gRPC interceptors set up in one place
(`internal/serve`): authentication, tracing, request metrics and panic recovery. A new layer has to
show how a handler can tell it ran. [Middleware madness](specs/middleware-madness.md) explains the
problem and the rules.

## The caller comes from the context

In v0, the user is a field on `PluginContext`, filled in by Grafana, and some calls also get the
user's tokens as forwarded headers. Each service exposes the caller in its own way.

In v3, the authentication interceptor checks the access token on every `grafana.plugin.v3` call and
puts the caller's `AuthInfo` in the `context.Context`. Handlers read it with `types.AuthInfoFrom(ctx)`
from authlib, and the request namespace with `auth.RequestNamespace(ctx)`. Clients that call back to
Grafana exchange the caller's token to act for them. There is one way to find out who is calling,
and it is the same in every service.

## Seven years of growth, cleaned up

The repository's first commit is from September 2019. Since then `main` has 1,287 commits and 335
tags, up to v0.303. Each release had to stay compatible, so new ways of doing things were added next
to the old ones. v3 is the point where each gets one way:

- **One SDK.** grafana-app-sdk's runtime moves in, and its repository is archived at GA.
- **One home for each concern.** Every environment variable is in `env`. Feature toggles are read
  only through OpenFeature. Object metadata goes through one accessor, `resource.Accessor`, based on
  Grafana's `pkg/apimachinery`.
- **Less code.** `data` uses generic vectors in place of generated ones (3,300 fewer lines). The
  experimental tree, AppManifest v1alpha1, CRD output, the resource stores and remote manifests are
  gone. Packages come back one at a time when a ported plugin needs them.
- **Smaller plugins.** Arrow, NATS and OpenFeature are linked only by plugins that import them. The
  app-sdk test app builds about 20% smaller than on `main`, and a backend-only plugin about 6%
  smaller.
