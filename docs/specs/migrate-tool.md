# Migration tool

A command in the tools module that moves a plugin to the current v3: from grafana-app-sdk, from plugin
SDK v0, or from an older v3 tag or commit.

Status: in progress (`--from v3`, `--from app-sdk --check`) · Last updated: 2026-12-17

## Why

Each port so far (app-examples#153, grafana#140672, grafana#140636) was done by hand, or by an agent
following `docs/migrating/`. The same mechanical edits came up every time: import paths, moved
packages, renamed functions, regenerated kinds, stale generated files. Each v3 change then meant
updating every open port by hand.

`//go:fix inline` cannot do this from v0 or app-sdk. Aliases in those modules would have to import v3,
and a binary that links v3 with v0 or app-sdk fails at init. A rewriter that runs on the plugin's
source is the only way to automate the mechanical part.

## Who reads what

| Reader | Uses |
| --- | --- |
| An app on grafana-app-sdk, without informers, watchers, operators or raw Kubernetes clients | `migrate --from app-sdk`, then [From grafana-app-sdk](../migrating/from-app-sdk.md) |
| A plugin on plugin SDK v0 | `migrate --from v0`, then [From plugin SDK v0](../migrating/from-plugin-sdk-v0.md) |
| Code already on v3 that moves to a newer commit | `migrate --from v3`, then [Changes between v3 commits](../migrating/changes.md) |

The guides and the tool describe v3 as it is now, never its history. A plugin coming from app-sdk or
v0 never reads `changes.md`.

An app that runs its own operator or informers, or uses client-go clientsets, controller-runtime or
CRDs, stays on grafana-app-sdk. An app with watchers or reconcilers can move only if it can do
without them: v3 delivers no resource events yet. The check says which, and changes nothing.

## Command

```sh
grafana-plugin-sdk migrate --from app-sdk|v0 [--check [--json]] [packages]
```

Build the CLI outside the plugin's module graph. If the plugin adds the tools module as a `tool`
dependency before it is ported, minimal version selection can raise the Kubernetes and apimachinery
versions that grafana-app-sdk needs and break the build. Add the `tool` line after the port.

Run it with `go run`, which builds it outside the plugin's module:

```sh
go run github.com/grafana/grafana-plugin-sdk-go/tools/v3/cmd/grafana-plugin-sdk@<version> \
  migrate --from app-sdk --check ./...
```

This needs a version whose `tools/go.mod` has no `replace`: a tag after `v3.0.0-alpha.1`, or a commit
of the `v3` branch after the switch to `go.work`.

`migrate --from v3` is for code already on v3, which has the tools module as a `tool` dependency:
`go tool grafana-plugin-sdk migrate --from v3 ./...`. It applies the `//go:fix inline` aliases that
v3's package moves keep (see the Renames decision in [the plan](v3-plan.md)), and runs until every
fix is applied. `--from app-sdk` can only `--check` today, and `--from v0` names the guide to follow
instead.

The steps below are for `--from v0` and `--from app-sdk`. `--from app-sdk --check` is available.

### Steps

1. **Check** (`--check` stops here). Writes a report, as Markdown or `--json`, with:
   - every SDK package the plugin and its dependencies import, and where each goes in v3;
   - blockers, with file and line: for app-sdk, the operator, informer and watch packages and
     `k8s.io/client-go`, which mean "stay on app-sdk"; for both, shared libraries still on v0 or
     app-sdk, such as `sqlds` or `grafana-aws-sdk`;
   - every use the tool cannot rewrite, with a link to the guide section.

   This is the plan that step 1 of [the porting guide](../migrating/README.md) asks for. The report
   ends with a verdict:

   | Verdict | When |
   | --- | --- |
   | `stay` | The app runs its own operator or informers, or uses client-go clientsets, controller-runtime or CRDs. |
   | `blocked` | A module the app depends on still imports grafana-app-sdk or plugin SDK v0. |
   | `decide` | The app has watchers or reconcilers, which v3 cannot run yet. It can move only if it can do without them, as the example apps did. |
   | `ready` | Everything else. Some uses still need changes by hand. |

   Uses in generated files are not listed: the report lists the files, which regenerating replaces.
2. **Rewrite.** Import paths, moved packages, renamed types and functions, and method calls the type
   information resolves, such as `obj.GetStaticMetadata().Identifier()` to
   `resource.IdentifierOf(obj)`.
3. **Mark.** Where no mechanical rewrite exists, write `// TODO(v3): <what>. See <guide link>` at the
   use and list it in the report: `PluginContext`, `CallResource` to a route, `QueryData` to
   `QueryChunkedData`, `simple.App` wiring.
4. **Finish.** Require v3 at the tag the tool came from and drop grafana-app-sdk or v0; regenerate the
   kinds with v3 codegen; delete generated files v3 no longer writes, such as `*_codec_gen.go` and
   `types.metadata.gen.ts`; check that the binary links neither app-sdk nor v0.

The tool does not build the plugin for you after step 4. The report ends with the commands to run.

## Design

- **Lives in `tools/v3`**, next to codegen. A rule changes in the same commit as the v3 API
  it describes, and that commit's tests fail without it.
- **No dependency on grafana-app-sdk or v0.** The tool loads the plugin's packages with
  `golang.org/x/tools/go/packages`, so types come from the plugin's own `go.mod`. Tests use small stub
  packages of the old SDKs in testdata, as `analysistest` does. Plugin binaries never link the tools
  module.
- **Rules are data.** One table per source: the old name (package path, type or function), the new
  one, the kind of rewrite (import, rename, method to function, mark) and the guide anchor. The same
  table drives the rewriter, its golden tests and the mapping tables in the guides, so the guides
  cannot drift from the tool.
- **Golden tests.** `testdata/migrate/<source>/before.go.txt` and `after.go.txt`, as for `v3`
  today; one directory per case once a source has several.

## Canaries

On every `v3` commit, CI runs `migrate` on a pinned commit of each canary, then builds and tests it. A
failure means the change needs a rule or a guide edit in the same pull request.

| Canary | Source | Pinned at |
| --- | --- | --- |
| [app-examples](https://github.com/grafana/app-examples) `example-todo-app` | grafana-app-sdk | `aea6ead` (main, before #153) |
| [app-examples](https://github.com/grafana/app-examples) `example-appsdktest-app` | grafana-app-sdk, with v0 handlers | `aea6ead` (main, before #153) |
| [noaa-datasource](https://github.com/ryantxu/noaa-datasource) | plugin SDK v0 `v0.303.3` | `e4099a6` |

Until the tool rewrites a canary completely, CI compares the report and the `TODO(v3)` markers with
a checked-in expectation, so the gap only shrinks.

## Tasks

- [x] `migrate --from app-sdk --check`, in `tools/internal/migrate`, with the verdicts above. On the
  app-examples apps before #153: todo and okr `decide`, appsdktest `blocked` by `grafana/apps/folder`,
  aisdk `ready`.
- [ ] `migrate --from v0 --check`.
- [ ] The rule engine: import paths and renames, with golden tests for each source.
- [ ] Canary CI job for the three canaries.
- [ ] `TODO(v3)` markers and the finish steps (go.mod, regenerate, stale files, link check).
- [ ] Generate the mapping tables in the guides from the rule tables.

## Open questions

- Should `migrate --from v3` also apply rules for v3 changes that have no alias?
- Does the report need a stable JSON schema for agents, or is Markdown enough?
