# Migration tool

A command in the tools module that moves a plugin to v3, from grafana-app-sdk or from plugin SDK v0.

Code already on v3 that moves to a newer commit is not a migration. It follows
[Changes between v3 commits](../migrating/changes.md), and `grafana-plugin-sdk fix` applies the
`//go:fix inline` aliases that v3's package moves keep (see the Renames decision in
[the plan](v3-plan.md)).

Status: in progress (`--from app-sdk`: check, rewrite and mark) · Last updated: 2026-12-17

## Why

Each port so far (app-examples#153, grafana#140672, grafana#140636) was done by hand, or by an agent
following `docs/migrating/`. The same mechanical edits came up every time: import paths, moved
packages, renamed functions, regenerated kinds, stale generated files. Each v3 change then meant
updating every open port by hand.

`//go:fix inline` cannot do this from v0 or app-sdk. Aliases in those modules would have to import v3,
and every plugin on v0 or app-sdk would link it. A rewriter that runs on the plugin's
source is the only way to automate the mechanical part.

## Who reads what

| Reader | Uses |
| --- | --- |
| An app on grafana-app-sdk, without informers, watchers, operators or raw Kubernetes clients | `migrate --from app-sdk`, then [From grafana-app-sdk](../migrating/from-app-sdk.md) |
| A plugin on plugin SDK v0 | `migrate --from v0`, then [From plugin SDK v0](../migrating/from-plugin-sdk-v0.md) |

The guides and the tool describe v3 as it is now, never its history. A plugin coming from app-sdk or
v0 never reads `changes.md`.

For a fully native port, an app that runs its own operator or informers, or uses client-go
clientsets, controller-runtime or CRDs, stays on grafana-app-sdk. An incremental migration
can retain that configured runner through app-sdk appadapter.Runnable in v3 RunOpts. An app with watchers or reconcilers can move only if it can do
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

`--from app-sdk` checks with `--check`, and otherwise runs steps 2 and 3. `--from v0` names the guide
to follow instead.

### Steps

1. **Check** (`--check` stops here). Writes a report, as Markdown or `--json`, with:
   - every SDK package the plugin and its dependencies import, and where each goes in v3;
   - blockers, with file and line: for app-sdk, the operator, informer and watch packages and
     `k8s.io/client-go`, which mean "stay on app-sdk"; for both, shared libraries still on v0 or
     app-sdk, such as `sqlds` or `grafana-aws-sdk`;
   - every use the tool cannot rewrite, with a link to the guide section;
   - modules of Grafana apps, such as `github.com/grafana/grafana/apps/folder`, that only the
     plugin imports: they do not block, because the app can call those APIs with the schemaless
     client instead;
   - project files: codegen config fields v3 removed, a `goGenPath` that is not set (app-sdk wrote
     `pkg/generated/`, v3 writes `pkg/apis/`), the `package.json` kinds script, mage files and
     `go.mod` requirements;
   - generated code: the directories to regenerate, generated files outside `goGenPath`, and
     files v3 no longer writes, such as `*_codec_gen.go` and `types.metadata.gen.ts`.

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
   `resource.IdentifierOf(obj)`. The edits are made on the source text, then the file is formatted.
   A name with a rule of its own that is not a move, a name the v3 package does not declare, and a
   function whose signature differs keep the old import; the file's other uses of that package
   move to the new path. Generated files are left for regenerating.
3. **Mark.** Where no mechanical rewrite exists, write `// TODO(v3): <names>: <what>` above the
   top-level declaration with the uses, one line for each note: `PluginContext`, `CallResource` to
   a route, `simple.App` wiring. A file with a `TODO(v3)` comment is not rewritten again.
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
- **What v3 declares.** `v3names.txt` lists the exported names of each v3 package that a rule moves
  to, with each function's signature. A name with no rule of its own is a move only if the v3
  package declares it with the same signature, once the moved import paths are mapped. When a v3
  package changes, `TestV3Names` fails: rerun it with `UPDATE_GOLDEN=1`, and add a rule for a name
  that goes.
- **Golden tests.** Each app in `testdata/<source>` has its report (`<app>.md`) and, for the apps
  the rewrite covers, the files it writes (`<app>.rewrite.txt`).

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
  app-examples apps before #153: todo and okr `decide`, appsdktest and aisdk `ready`
  (appsdktest calls the folder API without `grafana/apps/folder`).
- [ ] `migrate --from v0 --check`.
- [x] The rule engine for app-sdk: import paths, names, metadata chains, with golden tests.
- [x] `TODO(v3)` markers.
- [ ] Canary CI job for the three canaries.
- [ ] The finish steps: go.mod, regenerate, delete stale files, link check. The report lists them;
  the tool does not do them yet.
- [ ] Generate the mapping tables in the guides from the rule tables.

## Open questions

- Does the report need a stable JSON schema for agents, or is Markdown enough?

## App-examples review (20 December 2026)

Tested against `grafana/app-examples` commit `9adcc48763bf12b8c58462bdc3a472bf6aef6f1c`
(app-sdk v0.68.0), using an isolated checkout and `GOWORK=off`.

| Example | Go check | Source rewrite | Manifest conversion |
| --- | --- | --- | --- |
| AI SDK | ready, no load errors | 70 moves, 62 manual markers, 19 files | passes |
| AppSDK test | ready, no load errors | 45 moves, 57 manual markers, 17 files | passes |
| OKR | decide: watchers | 30 moves, 46 manual markers, 15 files | passes |
| Todo | decide: watchers | 40 moves, 32 manual markers, 12 files | passes |
| Bookmark | frontend only; no Go module | not applicable | passes |

All five manifests also pass the public app-sdk typed import/export round trip,
including group schemas and role grants. The private converter keeps a pinned,
unedited Bookmark fixture as regression coverage. Native manifests contain both
the derived settings group and the imported API group.

These are migration trials, not completed ports: CUE roots, generated code and Go
handler wiring still require finishing. Watchers can remain functional through
app-sdk `plugin.Run` or `appadapter.Runnable` while migrating incrementally; that
path retains app-sdk dependencies. The `decide` verdict concerns a fully native port.

The project scan now flags `manifestFileName` and checks the conventional
`src/plugin.json` / `src/app-sdk-manifest.json` pair (or files at the module root).
It reports the exact manifest command or the conversion error without writing files.
An existing `plugin.api.json` is validated and never replaced from legacy inputs.
