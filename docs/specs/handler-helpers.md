# Handler helpers

Write admission, conversion and route handlers against a kind's Go types, not the protobuf.

Status: proposed · Last updated: 2026-12-17

## Why

Porting Grafana's core apps to v4 (grafana/grafana#140636) showed every app repeating the same code
around its handlers:

- Admission: check the group and kind, decode `ObjectBytes` into the kind's type, re-encode a mutated
  object, and turn an `apierrors` error into a `StatusResult` with its causes (preferences' `deny`).
- Conversion: loop over `Objects`, decode each, set the target `apiVersion`, encode, echo `Uid`, and
  build a `StatusResult` on failure (playlist's `conversionError`). Several kinds have versions with
  the same schema, so their conversion only rewrites `apiVersion`.
- Routes: ServeMux patterns are written by hand, such as
  `"GET /apis/" + v1.APIGroup + "/{version}/namespaces/{namespace}/preferences/merged"`. A typo
  compiles and answers 404. The generator already knows every route: `routes.Parse` resolves each
  one's pattern, and route clients are generated from the same operations.

The generated protobuf types stay the API. These helpers build a `pluginproto` service from typed
functions, as `routes.NewRouteHandler` builds one from an `http.Handler`. A handler that needs the
protobuf still implements the service directly.

## Admission and conversion

### Status results

Two functions convert between a Kubernetes status error and the protobuf `StatusResult`, keeping the
code, reason, message and details with their causes:

```go
resource.StatusResult(err error) *pluginproto.StatusResult // apierrors.APIStatus, or an internal error
resource.StatusError(r *pluginproto.StatusResult) error     // *apierrors.StatusError
```

Hosts need the second; Grafana's adapter has its own copy today.

### Admission

Package `admission` builds an `AdmissionServiceServer` from functions per kind:

```go
admission.NewHandler(
	admission.For(v1.WidgetKind(), admission.Funcs[*v1.Widget]{
		Mutate:   func(ctx context.Context, req admission.Request[*v1.Widget]) (*v1.Widget, error) { … },
		Validate: func(ctx context.Context, req admission.Request[*v1.Widget]) error { … },
	}),
)
```

- `Request[T]` has the operation, the object, the old object (nil on create) and the namespace.
  Objects are decoded with the kind's JSON codec.
- One review mutates, then validates the mutated object, as the host sends one call for both.
  Either function may be nil.
- A mutated object is encoded into `ObjectBytes`; without `Mutate`, `ObjectBytes` is left empty and
  the host keeps the object.
- A returned `apierrors` error denies the request with its status; `field.ErrorList` helpers give
  `Invalid` with causes. Any other error denies it as an internal error.
- A kind or version the handler has no entry for is denied with `BadRequest`. Operations other than
  create and update are allowed unless the functions are registered for them (see open questions).

### Conversion

Package `conversion` builds a `ConversionServiceServer` from functions per version pair:

```go
conversion.NewHandler(
	conversion.Func(v1alpha1.WidgetKind(), v1.WidgetKind(), func(ctx context.Context, in *v1alpha1.Widget) (*v1.Widget, error) { … }),
	conversion.Func(v1.WidgetKind(), v1alpha1.WidgetKind(), func(ctx context.Context, in *v1.Widget) (*v1alpha1.Widget, error) { … }),
	conversion.SameSchema(v0alpha1.PlaylistKind(), v1.PlaylistKind()),
)
```

- Each object is decoded by its own `apiVersion`, converted with the function for its version and the
  target's, and encoded. The output's `apiVersion` and `kind` are set by the handler, not the function.
- An object already in the target version is returned as it is.
- `SameSchema` registers both directions for kinds whose versions share a schema: only `apiVersion`
  changes, and the rest of the JSON is kept byte for byte.
- `Uid` is echoed. A missing pair, or an error, fails the whole request with a `StatusResult`, as
  Kubernetes conversion webhooks do.

## Generated route helpers

For each version with routes, the generator writes `routes_gen.go` next to the route client, from the
same `routes.Parse` result and with the same operation names:

```go
const (
	GetHelloPattern       = "GET /apis/testapp.grafana.app/v1/namespaces/{namespace}/hello"
	EchoPattern           = "POST /apis/testapp.grafana.app/v1/echo"
	DescribeWidgetPattern = "GET /apis/testapp.grafana.app/v1/namespaces/{namespace}/widgets/{name}/describe"
)

type RouteHandlers struct {
	GetHello       http.HandlerFunc
	Echo           http.HandlerFunc
	DescribeWidget http.HandlerFunc
}

// Register adds each handler to mux under its pattern. It returns an error
// naming the declared routes that have no handler.
func (h RouteHandlers) Register(mux *http.ServeMux) error
```

- Patterns include the method and the full `/apis/<group>/<version>` path, as `NewRouteHandler`
  dispatches them. They come from `routes.Parse`, so they match the router's own patterns,
  including catch-all `{path...}` parameters.
- A missing handler is an error from `Register`, at startup, not a 404 per request. An app that serves
  part of a version on purpose registers the patterns it serves itself.
- A version is one `RouteHandlers`. An app that serves a route in two versions registers the same
  function in both, instead of a `{version}` wildcard.
- Request parsing comes next: `ParseGetHelloRequest(r *http.Request) (GetHelloRequest, error)` reads
  the query into the generated `Params` (the inverse of `resourceclient.QueryValues`) and decodes the
  body, so server and client share the request types. Typed handlers,
  `func(ctx, GetHelloRequest) (*GetHelloResponse, error)`, could follow once parsing is in use.

## Open questions

- **Where the status helpers live.** `resource` (recommended: kinds and objects are there, and it is
  linked by every app) or a small package of their own. `resource` would then import `pluginproto`.
- **Delete and connect admission.** Whether `Funcs` gets fields for them, or whether apps implement
  the service directly for those, which none of the ported apps do yet.
- **Conversion through a hub.** With three or more versions, functions to and from one version, chained,
  are fewer than one per pair. Add `conversion.Hub` if an app needs it.
- **Settings and managed routes.** Whether `RouteHandlers` covers settings resource paths
  (`app/instance/resources/…`) and routes served per parent object through `ResourceHandlers`, or
  only routes of a version and of a kind.

## Tasks

- [ ] `resource.StatusResult` and `resource.StatusError`, with tests from Grafana's adapter cases.
- [ ] Package `admission`, used by the test app's admission.
- [ ] Package `conversion` with `SameSchema`, used by the test app's conversion.
- [ ] Generated `routes_gen.go`: patterns and `RouteHandlers.Register`, used by the test app's routes.
- [ ] Generated request parsing for the routes' parameters and bodies.
- [ ] Update the migration guides, and port playlist and preferences in grafana/grafana#140636 to
      the helpers.
