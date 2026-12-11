# Patches carried by this fork

`millicast/llm-d-batch-gateway` keeps Dolby's patches to the batch gateway on the branch `patched/v1.1.0`, which
starts at upstream's tag `v1.1.0` (aa4af7c). `main` stays upstream's. Each patch is one pull request against
`patched/v1.1.0`, with tests that fail without it. Generic patches are proposed upstream once they are stable.

## Patches 3 and 4: retry waits grow from `initial_backoff`, with no cap

- **Rule (patch 3):** the wait before retry n is `initial_backoff × backoff_growth^(n−1)`, drawn within ±50 % of
  itself, then at least the `Retry-After` of a 429 or 503 (never jittered). The same rule holds for every retryable
  outcome: a 429, a 5xx or a network error. Upstream waits a 429's `Retry-After` as it is, or 3 × `initial_backoff`
  doubled per retry without one, aims at half of `max_backoff` for 502, 503 and 504, and clamps every wait to
  [`initial_backoff`, `max_backoff`], which cuts off the jitter's lower half on the first retry.
- **Rule (patch 4):** `max_backoff` is optional. Unset, the waits have no cap; set, it still caps each wait and must
  be at least `initial_backoff`. Upstream requires it.
- **New setting:** `backoff_growth` in each gateway entry (`model_gateways.<model>` and `global_inference_gateway`),
  a finite number of 1 or more. Unset, it is 2, the doubling upstream uses.
- **Files:** `pkg/clients/http/http_client.go`, `pkg/clients/inference/inference_client_resolver.go`,
  `internal/processor/config/config.go`, and the chart: `templates/processor-configmap.yaml` renders `max_backoff`
  and `backoff_growth` only when set, and `values.yaml` documents both.
