# Instances

Use `plugin.RunOpts.ManageInstances` when handlers share dependencies constructed from a
parent resource. An `Instance` holds handlers and cleanup for one revision of
that resource. For example, routes can share a SQL connection pool constructed from
the resource's connection settings. The SDK privately manages caching and lifetime.

```go
func Configure(_ plugin.StandardConfig) (plugin.RunOpts, error) {
    opts := plugin.RunOpts{
        Manifest: manifestdata.LocalPluginManifest(),
        InstanceDefaults: plugin.InstanceConfig{IdleTimeout: 10 * time.Minute},
    }
    err := opts.ManageInstances(
        databasev1.DatabaseKind().GroupResource(), newDatabaseHandlers,
    )
    return opts, err
}
```

Pass `Configure` to `plugin.Run`. This example uses the generated manifest and
kind packages and an application factory named `newDatabaseHandlers`.
See the [test app](../testapp/pkg/testapp/app.go) for a complete registration.

Registration enables routes, data queries and resource health together. A health
check can initialize the instance, and subsequent routes and queries reuse it.
If the instance does not supply a service, its direct handler is used when present;
otherwise the request returns `Unimplemented`. Admission and conversion stay direct.
Invalid scope, negative limits or duplicate registrations return an error without changing the config.
Call `opts.ManageInstances` again for each additional kind, using its
`Kind().GroupResource()` and factory. Set direct handlers and custom
`Close` before registering instances: registration wraps both and preserves prior cleanup.
If a registration fails, return `opts, err` so `plugin.Run` can close earlier registrations.

The `schema.GroupResource` group and plural resource name are required and match exactly. Only parents
with that group and resource use the factory. All API versions and namespaces of
that resource type share this registration, with separate cache entries by parent
identity and revision. Other resource types go directly to the supplied handlers,
without construction or instance-key validation. Without a direct handler, an
unmatched resource returns `Unimplemented`.

Set the manifest before registering instances so plugin-specific limits apply.
Custom hosts can use `opts.Handlers` directly and call `RunOpts.Close` after serving stops. The manager and its
individual adapters are private.

A factory returns:

```go
type InstanceFactoryFunc func(context.Context, *pluginproto.ResourceObject) (plugin.Instance, error)

// A typical factory result:
return plugin.Instance{
    QueryChunkedData: handler,
    CheckHealth: handler,
    Close: func() error {
        client.CloseIdleConnections()
        return nil
    },
}, nil
```

Unlike v0, v3 does not discover a handler's `Dispose()` method. Set `Instance.Close`
explicitly; see [instance cleanup](migrating/from-plugin-sdk-v0.md#startup-and-instance-cleanup).

The factory receives a private copy of the parent. Instances and their handlers
may serve concurrent requests. Do not retain the factory's context or caller
credentials. Use each handler invocation's context for the caller's identity and
outgoing requests. The factory context retains the initiating caller's values,
but its cancellation follows the callers waiting for construction and instance
shutdown, not the initiating caller's deadline alone. The context is also canceled
when construction returns; manage longer-lived work through the cleanup callback.

## Identity and lifetime

The key is **namespace + group + API version + resource + name + RV**. Namespace
may be empty for a cluster-scoped parent. Group, API version, resource, name and RV are required for every managed service.
The resource is the plural API resource name, not the kind. A route parent’s namespace must equal the route request namespace, even
when either is empty. Missing group/version or conflicting namespace/group fields
are rejected; the adapter does not fill or rewrite parent fields.

A key must describe the same factory inputs on every request, including decrypted
secure values. Hosts must provide those values consistently and change RV when the
configuration changes.

Only one entry is available for reuse per namespace, group, resource and name.
A request with a different RV or API version immediately retires that entry and
starts constructing its replacement. Requests that already acquired the old entry,
including callers still waiting for construction, finish using it. Cleanup runs
once they all release it. A retired factory cannot put its entry back in the cache.
A failed replacement returns its error; it does not restore the previous entry.

Revisions follow request arrival order, under the manager's lock. They are opaque
strings and are not compared numerically. A late request carrying an older revision
replaces the current entry again; it never reuses a retired entry.

Concurrent requests for one key share construction. One caller can cancel without
canceling construction for the others. When no callers remain, the factory is
canceled; callers reusing that cache entry wait for it to return before retrying.
A revision change can retire it and start a separate construction. Failed
constructions are not cached. A returned instance's cleanup runs even when the
factory also returns an error; alternatively, release partial resources yourself
and return empty `Instance`.

## Cache settings

Each manager starts with capacity 128 and expiration disabled. Set
`RunOpts.InstanceDefaults` before registration to change the defaults for all
managers. Each registration resolves a copy of the defaults for its resource.

### Grafana custom.ini

When Grafana launches a plugin, set flat keys under its existing plugin section.
Grafana forwards them to that plugin with the `GF_PLUGIN_` prefix.

```ini
[plugin.testapp-app]
instances_capacity = 256
instances_idle_timeout = 5m
instances_widgets_testapp_app_capacity = 32
```

The widget manager gets 32 entries. Other managers in this plugin get 256 each.
All inherit the five-minute idle timeout. Grafana treats the whole section suffix
as the plugin ID, so keep these keys under `[plugin.testapp-app]`.

### Plugin process INI

Files passed to `plugin.Run` with `--config` also support nested sections. The SDK
applies the following layers in order, overriding only the fields supplied.
Set `RunOpts.Manifest.ID` before calling `ManageInstances`. Resources use the
plural name followed by the full API group, across all versions and namespaces.

```ini
[plugin.instances]
capacity = 256
idle_timeout = 5m

[plugin.instances.widgets.testapp-app]
ttl = 1h

[plugin.testapp-app.instances]
capacity = 64

[plugin.testapp-app.instances.widgets.testapp-app]
capacity = 32
```

The widget manager in `testapp-app` gets 32 entries, a five-minute idle timeout
and a one-hour TTL. Its other managers get 64 entries each and inherit the idle
timeout. The last two sections apply only to `testapp-app`.

Within each section the usual [source precedence](configuration.md) applies.
For example, `GF_PLUGIN_INSTANCES_IDLE_TIMEOUT=10m` sets a shared timeout.
`cfg:plugin.testapp-app.instances.widgets.testapp-app.idle_timeout=0` disables
idle expiration for this plugin's widgets. `--config-check` checks that each flat key in
the file ends in `capacity`, `ttl` or `idle_timeout` and that its value parses. Which
resource a flat key names, and environment overrides for one resource, are checked
when `ManageInstances` registers it.

Zero capacity selects 128. Zero TTL or idle timeout disables that expiration.
Negative values are rejected.

`IdleTimeout` starts an idle timer when the last active request
releases an entry. A new request cancels that timer; the next idle period starts
when all requests finish again. Long requests and streams are never idle. Expiration
closes the entry automatically without needing another request. Zero disables idle
expiration; negative values are rejected. It is independent of TTL: whichever
limit is reached first retires the entry.

TTL starts when construction succeeds and does not reset on access. Expired entries
are removed automatically, even without new requests. A subsequent request builds a
new instance for the same key. Active requests continue using the expired instance;
its cleanup waits for them to finish. Eviction and shutdown cancel its expiration timer.

The LRU bounds cached entries; construction and evicted
instances still serving requests may temporarily exceed it. Eviction removes an
entry from lookup immediately. Cleanup runs once, outside the cache lock, after
all requests using that entry finish. Streaming requests keep their instance
until the handler returns.

`RunOpts.Close` rejects new requests, cancels construction, and waits for requests and
cleanup to finish. `ManageInstances` supplies this callback; `Run` calls it after
serving and runners stop, including on startup failures, before tracing shuts down.
Cleanup errors are joined with the run error. If you do not use `Run`, call `RunOpts.Close`
after serving stops. Factories must honor cancellation;
handlers and cleanup must return. Do not call it from the factory, a managed
handler, or its cleanup callback. Concurrent or repeated calls are safe. Cleanup
errors during eviction are logged; cleanup errors during shutdown are also
returned from `RunOpts.Close`.

## Direct handlers

Admission and conversion remain directly registered: their messages do not carry
a parent settings object. Factories return `Instance`, which exposes
only routes, data queries and resource health.
Resource-less `CheckHealth` still runs the process health check, without creating
an instance. Requests without a parent use the direct handler
when configured. Requests with a parent matching the configured group and resource use the factory's handler, falling back to
the direct handler if that instance does not provide the service. Without either,
the adapter returns `Unimplemented`. A missing parent without a direct handler is
`InvalidArgument`. Factory errors propagate without falling back.

The [test app](../testapp/pkg/testapp/app.go) registers widget instances: it decodes
each cached widget revision once, scoped to `testapp.ext.grafana.app/widgets`, while its app-level hello and echo routes remain direct.
Its settings health handler stays direct and never invokes the widget factory.

For dev-server health and query inputs, set `"resourceType": "settings"` (or the
parent's actual plural resource name) alongside the `resource` JSON object.
Include `apiVersion`, `metadata.name`, `metadata.namespace` and
`metadata.resourceVersion` in that object. Parent-backed route inputs get the
resource name from the URL and RV from the parent's metadata.

## Lifecycle metrics

Collectors are shared across all instances in the process and registered
through `metrics.Register` on the default Prometheus registerer:

| Metric | Meaning |
| --- | --- |
| `plugins_instance_cached_entries` | Entries available for reuse, including construction in progress. |
| `plugins_instance_draining_entries` | Retired entries still held by requests or construction waiters. Decrements when the last holder releases; cleanup may still be running. |
| `plugins_instance_construction_failures_total` | Factory errors, including cancellation and recovered panics. |
| `plugins_instance_evictions_total{reason}` | Entries retired, counted once, with reason `revision`, `idle`, `ttl`, `capacity`, `construction_failed`, `canceled` or `shutdown`. |

All metrics have `group` (API group) and `resource` (plural resource name) labels.
Evictions also have `reason`. Namespace, name, API version and revision are not labels.
Series are created when a resource type is first used. Shutdown drains the instance's gauge
contributions to zero; counters remain cumulative.
