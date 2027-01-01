# AGENTS.md

This file guides AI coding agents working in this repository. Humans may find it useful too.

## What this is

The `v3` branch of the Grafana plugin SDK for Go: `github.com/grafana/grafana-plugin-sdk-go/v3`.
It merges the plugin SDK and grafana-app-sdk into one SDK in which versioned APIs (kinds,
described in an AppManifest) are the native way to build plugins, and the `grafana.plugin.v3`
gRPC protocol carries them as generated protobuf types. `main` is the v0 SDK; do not port v3
changes there unless asked.

The plan and its decisions are in `docs/specs/v3-plan.md`. Read it before changing package
boundaries or public APIs, and record new decisions there.

To port a plugin to v3 (from plugin SDK v0 or from grafana-app-sdk), follow
`docs/migrating/README.md`. To move a plugin to a newer v3 commit, follow
`docs/migrating/changes.md`.

## Modules

| Path | Module | Purpose |
| --- | --- | --- |
| `/` | `github.com/grafana/grafana-plugin-sdk-go/v3` | Runtime packages that plugins import |
| `tools/` | `github.com/grafana/grafana-plugin-sdk-go/tools/v3` | `grafana-plugin-sdk` CLI, codegen, mage build targets. Build time only |
| `magefiles/` | separate module | Mage targets for this repository |

Run every Go command in both the root module and `tools/` (`go -C tools ...`).

`go.work` puts the three modules in one workspace, so `tools` builds against the runtime module in
this repository. Outside it, `tools` gets the runtime module at the version `tools/go.mod` requires,
and CI builds it that way too (`GOWORK=off go -C tools build ./...`). When `tools` needs a runtime API
that is newer than that version, push the runtime change first, then require its commit in
`tools/go.mod` (`GOWORK=off go -C tools get github.com/grafana/grafana-plugin-sdk-go/v3@<commit>`).
A test that runs the go command on a module of its own sets `GOWORK=off`.

## Layout

- `manifest`, `resource`, `routes`, `resourceclient`, `grafanaclient`, `plugin`: versioned APIs and plugin serving.
- `backend`, `backend/*`: the plugin protocol handlers, data responses, HTTP client (`backend/httpclient`, `backend/httpsettings`).
- `data`, `logging`, `metrics`, `auth`, `buildinfo`, `env`: core packages.
- `data/arrow`, `featureflags`: opt-in packages (see below).
- `openapi`: OpenAPI conversion for build tools and the Grafana server.
- `kinds/`: CUE sources for the kinds the SDK owns. `apis/`: code generated from them, and
  the hand-written types of Grafana's discovery API (`apis/discovery`).
- `proto/`: protobuf sources. `genproto/v3/plugin`: generated Go code.
- `testapp/`: a backend-only app that uses each feature once, with its own kinds and generated
  code (`testapp/pkg/apis`). Run it from `testapp/` with `go -C ../tools run ./cmd/grafana-plugin-sdk dev --run ./pkg`, which
  also loads its request files (`testapp/testdata/requests`) and saved resources (`testapp/testdata/resources`).
  When you add a feature apps use, add it to the test app and its test.
- `internal/`: private packages. `docs/`: documentation and specs.

## Rules for v3 code

- **The generated protobuf types are the API.** Handlers take and return `genproto/v3/plugin`
  messages. Do not add hand-written mirror types or conversions. The protobuf uses the opaque API
  (edition 2024): use getters and setters; builder fields take pointers (`new("x")`).
- **No native Kubernetes.** No `k8s.io/client-go`, watch clients, operators, webhooks or CRDs.
  Calls to Grafana's APIs go through `resourceclient` over `grafanaclient` (plain HTTP).
- **Interceptors, not handler middleware.** Tracing (`otelgrpc`), request metrics
  (`grpc_prometheus`), panic recovery and auth are gRPC interceptors set up by `plugin.Run`
  (`internal/serve`). Do not add middleware that instruments calls again.
- **Tracing:** take tracers from the global provider with `otel.Tracer("<package path>")`. No
  package-level tracer setters.
- **Metrics:** register on `prometheus.DefaultRegisterer` through `metrics.Register`.
- **Environment variables:** use `Get` or `Lookup` from `internal/pluginconfig/settings`. Add launch variable names to
  `env`, which imports only the standard library. Keep the go-plugin handshake key and value in
  `internal/pluginconfig/settings`.
- **The user is in the context.** Handlers get the caller with `types.AuthInfoFrom(ctx)`, set by
  the auth interceptor. Never read a user or identity token from request headers.
- **Feature toggles:** read them only through the OpenFeature client from `featureflags.New`.
  Do not add other ways to read toggles (from request configuration, the environment or a list).
- **JSON:** `encoding/json/v2` is the only codec. Do not add json-iterator.
- **No `experimental` packages.** Add a package back only when a plugin being ported needs it.
- **Keep binaries small.** Before adding a dependency, check what it links
  (`go list -deps -f '{{with .Module}}{{.Path}}{{end}}' ./pkg | sort -u`) and measure a stripped
  `GOOS=linux GOARCH=amd64` binary with a blank import. `backend` must not link the outbound HTTP
  stack.
- **Opt-in packages.** `data/arrow` and `featureflags` are linked only by plugins that import
  them. No other package may import them or the modules they wrap.
- **OpenAPI tooling** (kin-openapi, package `openapi`, the heavier kube-openapi packages) stays out
  of the plugin runtime. Runtime packages may use only kube-openapi's `spec3`, `validation/spec`
  and `common` types.

The environment, opt-in and OpenAPI rules are enforced by forbidigo and depguard rules in
`.golangci.toml` and by tests in `internal/optionaldeps`. If one fails, fix the import; do not widen the exemptions without a
decision in the plan.

## Commands

```sh
go build ./... && go -C tools build ./...
go vet ./... && go -C tools vet ./...
golangci-lint run ./... && (cd tools && golangci-lint run ./...)   # or: mage lint
go test ./... && go -C tools test ./...                             # or: mage test
go mod tidy && go -C tools mod tidy
GOWORK=off go -C tools build ./...                                  # tools against the runtime version it requires
gofmt -l $(git ls-files '*.go')                                     # must print nothing
```

Some `tools` tests take over a minute (codegen runs goimports on every file); use
`-timeout 300s`.

## Generated code

Do not hand-edit generated files (`*_gen.go`, `*.pb.go`, `apis/**`). Change the source and
regenerate:

- Protobuf: edit `proto/plugin/v3/*.proto`, then `mage protobuf:generate` (needs `buf`,
  `protoc-gen-go` and `protoc-gen-go-grpc` at the versions in `proto/README.md`) and
  `mage protobuf:validate`.
- Kinds: edit `kinds/*.cue` or `testapp/kinds/*.cue`, then `mage kinds`. It builds the CLI from
  `tools/` and runs `generate` from the repository root on each, writing `apis/` (see
  `kinds/config.cue`) and `testapp/pkg/apis/` (see `testapp/kinds/config.cue`).
- OpenAPI schemas of `apis/`: `mage kinds` writes the manifest's from `kinds/*.cue`
  (`apis/apps/v1alpha1/openapi_gen.json`), and the discovery API's from the Go types in
  `apis/discovery/v1alpha2/types.go` (`openapi_gen.go` beside it). In those types, mark each field
  that can be missing with `+optional`. Tests in `tools/internal/cmd/gensdkschemas` fail when either
  file is out of date.

## Writing

- Present v3 as an evolution that makes versioned APIs natural, not as a list of removals.
- Do not describe routine changes in security terms.
- Doc comments and docs: short sentences, concrete names, no marketing.

## Commits and pull requests

- `v3` is protected: changes reach it through pull requests. Open every pull request for v3 work
  against the `v3` branch (`gh pr create --base v3`), never `main`, which is the default branch.
- Commits on `v3` start with `v3: ` (docs-only changes may use `specs: ` or `docs: `). Commits for
  `main` use conventional commits (`chore(deps): ...`, `fix(backend): ...`).
- Commits are signed. Never disable signing or bypass hooks.
- Keep changes focused, and run build, vet, lint and tests in both modules before committing.
- When a commit moves or renames a whole public package, keep the old path as `//go:fix inline`
  aliases (see the Renames decision in the plan): a `go:generate` line that runs
  `internal/cmd/genalias`. Add a use of it to `tools/cmd/grafana-plugin-sdk/testdata/fix` and mark
  its row *fix*. Do not write aliases for single renamed or removed names.
- When a commit changes an API that the guides in `docs/migrating/` (`from-app-sdk.md`,
  `from-plugin-sdk-v0.md`) map to, update the guide and the rules in `tools/internal/migrate` in the
  same commit, so both describe v3 as it is. If `TestV3Names` fails, rerun it with
  `UPDATE_GOLDEN=1` and add a rule for any name that went.
- When a commit renames or removes a public API, or changes behavior a plugin relies on, add a row
  to `docs/migrating/changes.md` in the same commit. Name the commit in a follow-up if it is not
  known yet. The page lists only the changes since the latest alpha tag: when one is tagged,
  remove the rows it includes.
- Never commit secrets, `.env` files or `.claude/`.
