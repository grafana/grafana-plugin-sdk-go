# Moving a plugin to v3

These guides are written for coding agents that port a plugin to
`github.com/grafana/grafana-plugin-sdk-go/v3`. People can follow them too.

- [From plugin SDK v0](from-plugin-sdk-v0.md): plugins built on `github.com/grafana/grafana-plugin-sdk-go`
  (plugin protocol v2), such as datasources and apps with `CallResource` or `CheckHealth` handlers.
- [From grafana-app-sdk](from-app-sdk.md): apps built on `github.com/grafana/grafana-app-sdk`.
  Apps that run their own operator or informers, or use client-go clientsets, stay on
  grafana-app-sdk. Apps with watchers or reconcilers move without them, or keep them on app-sdk's
  runner through `appadapter.Runnable` as a fallback (see
  [Retaining app-sdk watchers](from-app-sdk.md#retaining-app-sdk-watchers-during-migration)).

Both guides describe v3 as it is now. A plugin already on v3 that moves to a newer tag or commit
follows [Changes between v3 versions](changes.md) instead.

v3 is not released yet. Its packages change often, and some of what a plugin uses has not been ported.
The plan in [docs/specs/v3-plan.md](../specs/v3-plan.md) lists the decisions and what is left. Read it
before you start.

## How to port a plugin

### 1. Plan before you change code

Write a plan and get it reviewed before you edit anything. If your tool has a plan mode, use it.

The plan lists:

1. **Every SDK package the plugin imports**, including the ones its own dependencies import:

   ```sh
   go list -deps -f '{{if not .Standard}}{{.ImportPath}}{{end}}' ./... \
     | grep -E 'grafana-plugin-sdk-go|grafana-app-sdk' | sort -u
   ```

   Also list the shared libraries built on v0 or app-sdk types, such as `sqlds`, `grafana-aws-sdk`,
   `grafana-azure-sdk-go` and the `grafana/apps/*` modules. They have to move to v3 first, or be
   replaced.
2. **Where each one goes in v3.** Use the tables in the guide for your starting point.
3. **What has no v3 equivalent**, with the file and line that uses it and what the plugin needs from it.
4. **The order of the changes**, and how you will check each step (build, tests, binary size, running
   in Grafana).

A binary can link v3 together with plugin SDK v0, and with grafana-app-sdk v0.67.0 or later, but only
one of them serves the plugin. So the handlers move to v3 all at once: plan it so the plugin builds
again at the end, not after each package. Code that only calls v0 or app-sdk helpers can move later,
and keeps them in the binary until it does. grafana-app-sdk before v0.67.0 has its own copy of the
`grafana.plugin.v3` protobuf package and fails at init next to v3.

### 2. Report what is missing

If the plan finds something v3 does not have yet, report it before you work around it. Either:

- open an issue on [grafana/grafana-plugin-sdk-go](https://github.com/grafana/grafana-plugin-sdk-go/issues)
  with a title that starts with `v3: `, or
- post in `#proj-app-sdk-in-plugins` on Grafana's Slack.

Include:

- the plugin and the version of the SDK it uses today;
- the package, type or function it uses, and where (`pkg/plugin/datasource.go:42`);
- what the plugin needs it for, in a sentence or two;
- where you would expect it in v3, if you have an idea;
- whether the port can go on without it, and how.

The repository is public. Describe the use. Do not paste private plugin code, customer data or
credentials into the issue.

One report for each missing piece is easier to track than one long list. Link them from your plan.

### 3. Port

Follow the plan. Do not copy SDK code into the plugin to fill a gap you reported. Wait for the answer,
or leave a `TODO(v3): <issue link>` where the code would go.

Require v3 at its newest alpha tag, `v3.0.0-alpha.N` (see the
[tags](https://github.com/grafana/grafana-plugin-sdk-go/tags)). The runtime and tools modules are tagged together; use the same version
for both:

```sh
go get github.com/grafana/grafana-plugin-sdk-go/v3@<version>
go get github.com/grafana/grafana-plugin-sdk-go/tools/v3@<version>   # only if the plugin uses the build tools or codegen
```

To build on a change that is not tagged yet, use a commit of the `v3` branch for both modules.

### 4. Check the result

- `go build ./...`, `go vet ./...` and `go test ./...` pass.
- The plugin binary links neither plugin SDK v0 nor grafana-app-sdk, and not the plugin protocol v2
  protobuf. This must print nothing:

  ```sh
  go list -deps ./pkg/... | grep -E 'grafana-plugin-sdk-go($|/[^v])|grafana-app-sdk|genproto/pluginv2'
  ```

- `mage build:linux` builds. Note the binary size before and after.
- If you can, run the plugin in Grafana and exercise what it serves.

Write down what you changed, what you could not port and the issues you opened, next to the change (in
the pull request description, or in a `PLUGIN_SDK_V3.md` as the
[app-examples](https://github.com/grafana/app-examples) ports do).
