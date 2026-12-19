# Request performance metrics

The SDK registers these metrics on `prometheus.DefaultRegisterer`. They are available through
`CollectMetrics` and the process admin `/metrics` endpoint. Authentication metrics also apply
when the SDK serves in process; the host supplies the total request metrics in that mode.

| Metric | Labels | Measures |
| --- | --- | --- |
| `plugins_authentication_duration_seconds` | `outcome`: `success`, `rejected`, `error`, `canceled` | Access-token authentication, including any synchronous wait for signing keys. |
| `plugins_jwks_lookups_total` | `result`: `hit`, `rejected`, `background_refresh`, `wait` | Remote signing-key cache decisions. |
| `plugins_jwks_fetch_duration_seconds` | `outcome`: `success`, `error` | Actual remote fetches, including decoding and checking the key set. |

Authentication is timed at `AuthenticateAccessToken`, shared by the v2 and v3 request paths.
It excludes handler execution, request authorization, and requests rejected before this helper,
such as missing v3 metadata. With `InsecureSkipAuthentication`, it measures parsing rather than
signature verification. Cancellations and deadlines use `canceled`; unavailable keys or a failed
authenticator use `error`. No tokens, subjects, namespaces, URLs or key IDs are metric labels.

Remote key metrics are created on the first lookup. Static keys do not perform remote lookups.
`hit` means the lookup returns a cached key without scheduling a refresh. `rejected` means it
fails without fetching, including retry backoff. `background_refresh` returns the cached key
and schedules or joins a fetch. `wait` blocks for a fetch. Multiple requests can wait for the
same fetch, so lookup and fetch counts need not match. Background fetch time is not part of
the initiating request's authentication duration.

For average authentication time in seconds, grouped by outcome:

```promql
sum by (outcome) (rate(plugins_authentication_duration_seconds_sum[5m]))
/
sum by (outcome) (rate(plugins_authentication_duration_seconds_count[5m]))
```

For p95 authentication latency:

```promql
histogram_quantile(0.95,
  sum by (le) (rate(plugins_authentication_duration_seconds_bucket[5m]))
)
```

Scope these queries to the plugin or instance being investigated. The authentication histogram
has buckets from 10 microseconds to 10 seconds. Compare it with `grpc_server_handling_seconds`,
which includes authentication and handler execution (the whole call for a stream). Do not
subtract percentiles: they may describe different requests. The duration sum is elapsed time,
not CPU usage; a key-fetch wait can dominate it without consuming much CPU.
