# Middleware madness

Why v4 has one auth filter and almost nothing else between the wire and a plugin handler.

Status: motivation for the [v4 plan](v4-plan.md). The decision is in its "API types" row. For
the short version, see [Why v4](../why-v4.md#no-middleware-madness).

## The problem

A request to a plugin passes through many layers that each add something. Grafana wraps the call,
the transport adds headers and settings, and the SDK wraps the handler again. A plugin author sees
the result as a populated request and has no way to tell which layer filled it in, whether a layer
ran, or whether a missing value means "not sent" or "not applicable".

Call this middleware madness. It has six symptoms.

### 1. You don't know where it happens

Behaviour is spread over `grafana/grafana` (server and plugin client), the wire protocol, and the
SDK. To find where a field on `PluginContext` or a header on a request comes from, you read all
three. Nothing names the layer in the type, the doc comment or the trace.

### 2. You don't know if it happens

Whether a layer ran depends on how the plugin was started (v2 default chain, `ServeOpts`, a custom
`HandlerMiddleware` list), on the Grafana version, and on feature toggles. The same plugin binary
sees different requests in different hosts. A layer that did not run leaves no trace.

### 3. Implementing a function is not enough

In v0, a handler method is only part of a feature. To make a call work you also need the matching
middleware to run before it: tenant ID, contextual logger, header forwarding, error source, chunked
writer, and so on. A plugin that implements `QueryData` correctly can still behave wrongly because a
wrapper it did not know about was skipped or reordered.

### 4. Middleware adds properties nobody can remove

A layer adds a property to the request or context "in case a plugin needs it". Some plugin might
read it, and the layer cannot know which. So the property stays forever. Over time the request
carries data that most plugins ignore and that nobody dares to delete. Every addition is permanent
because removal cannot be checked.

### 5. A missing value is ambiguous

When a plugin reads a property a layer should have added, it gets the zero value in two different
cases: the layer added nothing because nothing applies, or the layer did not run. The plugin cannot
tell them apart. Code that treats "empty" as "no restriction" or "no setting" then does the wrong
thing quietly.

The rule for v4: a value that matters is either present, or absent with a reason the type states.
Never an empty value that could mean either.

### 6. Adding a function touches many files

Adding one method to v2 means editing the protobuf, the generated code, the hand-written request and
response types, `convert_from_protobuf.go` and `convert_to_protobuf.go`, the handler interface, the
adapter, every `*_middleware.go` that wraps handler interfaces (logging, tracing, metrics, error
source, tenant, chunked, HAR capture, alert forwarding), the test doubles, and then the same set in
`grafana/grafana`. Missing one file compiles fine and fails at run time.

## How big it is

Counts from `grafana/grafana` `main` and this repository's `main` branch, December 2026.

**Grafana's chain.** `CreateMiddlewares` in `pkg/services/pluginsintegration/pluginsintegration.go`
builds 18 client middlewares in front of every plugin call. Three are added only when configured
(`PluginLogBackendRequests`, `SendUserHeader`, `IPRangeACEnabled`). The last one must be the SDK's
error source middleware, "or any middlewares below it won't see the correct error source". Order is
a rule kept by a code comment. Grafana Enterprise appends its own middlewares to the list.

**The plugin client is a layer too.** `pkg/plugins/manager/client/client.go`, at the bottom of the
chain, removes connection, hop-by-hop and disallowed headers, but only on `CallResource`.

**Then the SDK wraps it again.** Inside the plugin, v0's `defaultHandlerMiddlewares` adds nine more:
tenant ID, contextual logger, tracing, metrics, logger, header forwarding, alert forwarding, HAR
capture and error source. The SDK's gRPC interceptors also trace and meter each call, so until v4
removed the middlewares, both instrumented the same call.

**Properties without an owner.** `pkg/services/pluginsintegration/pluginconfig/request.go` writes
51 `GrafanaConfig` keys onto requests: SQL limits, the app URL, feature toggles, the SOCKS proxy, and
AWS and Azure settings for plugins on a forward list. Most are written only when the value is not
empty. A plugin that finds a key missing cannot tell whether the setting is empty, the plugin is not
on the list, or the request came through a path that does not set it.

**Every handler method, many times.** Implementations of `QueryData` (counting files that declare
the method, without tests): 36 in this repository's `main` and 33 in `grafana/grafana`. Each new
method has to be added to each of them.

**A worked example: `QueryChunkedData`.**

- January 2026: Grafana adds the plumbing (grafana/grafana#116967, 30 files).
- August 2026: "QueryChunkedData: Add the same middleware as QueryData" (grafana/grafana#129155, 34
  files). For seven months, chunked queries went past the caching, header, cookie, OAuth token,
  forward ID, logging and metrics middlewares untouched. Nothing failed. A middleware that does not
  override a method passes it through `backend.BaseHandler` without a word.
- The same change adds `middleware_parity_test.go`, which parses the package's source to find types
  that declare one of the two methods but not the other. It has to parse source: at run time, a
  method promoted from `BaseHandler` looks the same as one the type declares.
- November 2026: the SDK returns `Unimplemented` when `ServeOpts` has no `QueryChunkedDataHandler`
  (#1846), and Grafana falls back to `QueryData` when a plugin does not implement it
  (grafana/grafana#138147).

**Methods that were added and taken back.** In 2024 the SDK added admission and conversion hooks
(#1044, 18 files), then gave every middleware those methods (#1019). In November 2026 it removed
them (#1822, 42 files, 3,502 lines deleted).

## What v0 looks like

```
Grafana ──► plugin client wrappers ──► gRPC ──► adapter
                                                   │
                                  convert_from_protobuf.go
                                                   │
        ┌──────────────────────────────────────────┘
        ▼
  tenant ► logger ► tracing ► metrics ► error source ► chunked ► HAR ► alert forwarder
        │
        ▼
     your handler
        │
  convert_to_protobuf.go
```

Nine `*_middleware.go` files in `backend/`, plus the outbound set in `backend/httpclient/`, plus
whatever Grafana adds before the call.

## What v4 does

- **The protobuf types are the API.** Handlers take and return the generated messages. There are no
  hand-written mirrors and no conversion layer, so a new method is a proto change and a handler.
- **No handler middleware chain.** `HandlerMiddleware` is gone.
- **Every call has an auth filter.** A gRPC interceptor in `internal/serve` checks the token on every
  `grafana.plugin.v3` method. The one exception, `ListManifests`, is named in code and
  documented there. The handler reads the caller with `types.AuthInfoFrom`.
- **Other cross-cutting work is a gRPC interceptor, only when needed.** Today that is request
  metrics, panic recovery and tracing (`otelgrpc`). They are set up in one place, `internal/serve`,
  and each does one thing.
- **Request data is in the request.** If a handler needs a value, it is a field on the message, or it
  is not provided. Layers do not add hidden context.

## Rules for adding a layer

Before adding an interceptor or wrapper to v4:

1. Say what it does in one sentence and name the file that sets it up.
2. Show how a handler can tell it ran. If it cannot, it does not belong.
3. Do not add a property to the request or context unless a handler in this repository reads it.
4. Show what a handler sees when the layer has nothing to add, and make that distinct from the layer
   not running.
5. Record the decision in [the plan](v4-plan.md).

## Where each v0 middleware goes

The plan decides each one in [phase 3](v4-plan.md#phase-3-the-v4-contracts). Status today:

| v0 middleware | v4 |
| --- | --- |
| tracing, metrics | gRPC interceptors in `internal/serve` (done) |
| alert forwarding | removed (done) |
| authentication | gRPC interceptor on every `grafana.plugin.v3` method (done) |
| tenant ID, contextual logger, header forwarding, HAR capture | `backend/v0adapter` only; v4 gets one only if a ported plugin needs it |
| logger | to fold into a server interceptor (open) |
| error source, chunked | to decide (open) |
