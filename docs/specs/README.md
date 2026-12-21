# Specs

Plans and designs for work on this SDK that takes more than one pull request.

A spec says what we are building, what has been decided, and what is left. Update it in the same pull
request as the change that makes it out of date: a ticked task, a decision, a new open question.

| Spec | Status |
| --- | --- |
| [Moving to v3](v3-plan.md) | Alpha |
| [Middleware madness](middleware-madness.md) | Motivation for the v3 interceptor rules |
| [Dev server](devserver.md) | In progress (HTTP requests on saved resources, plugin health, metrics, admission, conversion, request files) |
| [Handler helpers](handler-helpers.md) | Proposed: typed admission, conversion and route helpers |
| [Migration tool](migrate-tool.md) | Proposed: `grafana-plugin-sdk migrate` from grafana-app-sdk and plugin SDK v0 |
| [Router conversions](router-conversions.md) | SDK and CLI available in the workspace. Grafana integration pending. |
| [Router admission](router-admission.md) | SDK, CLI and dev server available. Grafana integration pending. |
