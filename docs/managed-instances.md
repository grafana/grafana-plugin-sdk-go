# Managed instances

Use `plugin.NewInstanceManager` when handlers share dependencies constructed from a
parent resource, such as a datasource's configured HTTP client. Its `Config` method
registers selected services and wires manager cleanup:

```go
func run(direct plugin.Handlers, factory plugin.InstanceFactory) error {
    instances, err := plugin.NewInstanceManager(direct, factory,
        plugin.WithInstanceCapacity(128),
        plugin.WithInstanceTTL(10*time.Minute),
    )
    if err != nil {
        return err
    }
    config, err := instances.Config(plugin.ManagedData, plugin.ManagedHealth)
    if err != nil {
        return errors.Join(err, config.Close())
    }
    return plugin.RunConfig(config)
}
```

Import `errors`, `time` and `github.com/grafana/grafana-plugin-sdk-go/v4/plugin` for this example.
Select `ManagedRoutes`, `ManagedData` and/or `ManagedHealth` explicitly; a lazy
factory cannot declare services before its first request. Unselected services keep
their direct handlers, including nil for disabled services. `Config()` without
selections returns the direct handlers with manager cleanup. Unknown selections
return an error and a config whose `Close` still releases the manager. Individual
adapters remain available for custom composition; in that case, wire `Config.Close`
to `instances.Close`.

A factory returns:

```go
type InstanceFactory func(context.Context, *pluginproto.ResourceObject) (plugin.ResourceHandlers, error)

// A typical factory result:
return plugin.ResourceHandlers{
    DataQuery: handler,
    Health:    handler,
    Close: func() error {
        client.CloseIdleConnections()
        return nil
    },
}, nil
```

The factory receives a private copy of the parent. Instances and their handlers
may serve concurrent requests. Do not retain the factory's context or caller
credentials. Use each handler invocation's context for the caller's identity and
outgoing requests. The factory context retains the initiating caller's values,
but its cancellation follows the callers waiting for construction and manager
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
configuration changes. A changed API version also creates a separate instance.
Revisions are opaque strings: the SDK does not order them or assume that a later
request carries a newer revision.

Concurrent requests for one key share construction. One caller can cancel without
canceling construction for the others. When no callers remain, the factory is
canceled; it must return before another factory starts for that key. Failed
constructions are not cached. A returned instance's cleanup runs even when the
factory also returns an error; alternatively, release partial resources yourself
and return an empty instance.

Options are optional: capacity defaults to 128 and TTL defaults to zero (disabled).
`WithInstanceCapacity(0)` selects the default capacity; `WithInstanceTTL(0)` disables
expiration. Negative values are rejected. Repeated options use the last value.

TTL starts when construction succeeds and does not reset on access. Expired entries
are removed automatically, even without new requests. A subsequent request builds a
new instance for the same key. Active requests continue using the expired instance;
its cleanup waits for them to finish. Eviction and shutdown cancel its expiration timer.

The LRU bounds cached entries; construction and evicted
instances still serving requests may temporarily exceed it. Eviction removes an
entry from lookup immediately. Cleanup runs once, outside the cache lock, after
all requests using that entry finish. Streaming requests keep their instance
until the handler returns.

`Close` rejects new requests, cancels construction, and waits for requests and
cleanup to finish. The manager's `Config` method supplies `Config.Close`; `Run` calls it after
serving and runners stop, including on startup failures, before tracing shuts down.
Cleanup errors are joined with the run error. If you do not use `Run`, call `Close`
after serving stops. Factories must honor cancellation;
handlers and cleanup must return. Do not call it from the factory, a managed
handler, or its cleanup callback. Concurrent or repeated calls are safe. Cleanup
errors during eviction are logged; cleanup errors during shutdown are also
returned from `Close`.

## Direct handlers

Admission and conversion remain directly registered: their messages do not carry
a parent settings object. Factories return `ResourceHandlers`, which exposes
only routes, data queries and resource health.
Resource-less `CheckHealth` still runs the process health check, without creating
an instance. For selected services, requests without a parent use the direct handler
when configured. Requests with a parent use the factory's handler, falling back to
the direct handler if that instance does not provide the service. Without either,
the adapter returns `Unimplemented`. A missing parent without a direct handler is
`InvalidArgument`. Factory errors propagate without falling back.

The [test app](../testapp/pkg/testapp/app.go) selects only `ManagedRoutes`: it decodes
each widget revision once, while its app-level hello and echo routes remain direct.
Its settings health handler stays direct and never invokes the widget factory.

For dev-server health and query inputs, set `"resourceType": "settings"` (or the
parent's actual plural resource name) alongside the `resource` JSON object.
Include `apiVersion`, `metadata.name`, `metadata.namespace` and
`metadata.resourceVersion` in that object. Parent-backed route inputs get the
resource name from the URL and RV from the parent's metadata.
