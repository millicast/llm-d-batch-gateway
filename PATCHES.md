# Patches carried by this fork

`millicast/llm-d-batch-gateway` keeps Dolby's patches to the batch gateway on the branch `patched/v1.1.0`, which
starts at upstream's tag `v1.1.0` (aa4af7c). `main` stays upstream's. Each patch is one pull request against
`patched/v1.1.0`, with tests that fail without it. Generic patches are proposed upstream once they are stable.

## Patch 2: one AIMD cut a window

- **Rule:** after a cut to L, the next L−1 line results (successes and cut signals alike) cannot cut again, and the
  L-th may. A cut signal inside the window cuts nothing and only resets the success count. A cut at `min` still opens
  a window. Upstream cuts at every signal (a final 429 or 5xx, or a success that needed a capacity retry), so a burst
  of refused lines cuts the limit once per line.
- **Metrics:** the AIMD decrease counter counts applied cuts, not held ones.
- **Configuration:** none. The decided `backoff_factor` 0.75 is configuration; the shipped float floor is exact for it.
- **Files:** `internal/util/semaphore/aimd.go` (`RecordRateLimit` reports whether it cut),
  `internal/processor/pipeline/dispatcher_aimd.go`.

## Patch 14: a success after a capacity retry neither cuts nor counts (rule A)

- **Rule:** a line that succeeds after a capacity retry (a retried 429 or 5xx) gives AIMD no cut and does not count
  toward a rise; it resets the success count and uses up a place in patch 2's window, like every result. Only a final
  429 or 5xx cuts. Upstream cuts the limit for such a success (`capacity_retry`).
- **Depends on:** patch 2 (the window).
- **Files:** `internal/util/semaphore/aimd.go` (`RecordRetriedSuccess`), `internal/processor/pipeline/dispatcher_aimd.go`.

## Patch 15: hold or cut the limit by the share of tries refused with 429 (controller 5)

- **Rule:** with `hook_controller` on, each second the processor takes, per endpoint, the share of tries (first tries
  and retries) in the last `hook_span` that got a 429: every 429, a line's final one and queue time-outs included; 5xx
  are not counted. At `hook_hold_share` or more the success count resets, so the limit holds. At `hook_cut_share` or
  more the limit is cut by `backoff_factor`, at most once every `hook_cut_every`, and holds in between. That cut is
  paced by time only: patch 2's window does not hold it, and it opens a new window, which then holds a final-429 cut.
  Below the hold share the limit climbs as configured. A final 429 or 5xx still cuts once a window (patch 2).
- **Patch 14 with the controller on:** a success after a capacity retry carries no signal: no cut, no count toward a
  rise and no reset; it only uses up a window place. With the controller off, patch 14's rule stands.
- **Metrics:** the AIMD decrease counter gets the signal `hook_share`; a cut at `min` counts, as in patch 2.
- **Configuration:** under `concurrency.aimd`: `hook_controller` (default false), `hook_hold_share` (0.05),
  `hook_cut_share` (0.20), `hook_span` (5s, whole seconds) and `hook_cut_every` (5s), checked only when the controller
  is on. The tick is fixed at 1 s. The chart renders all five.
- **Depends on:** patches 2 and 14.
- **Files:** `internal/util/semaphore/aimd.go` (`ApplyHookShare`), `internal/util/semaphore/hookshare.go`,
  `internal/processor/worker/worker.go` (the ticker; a warning when a client cannot count),
  `pkg/clients/http/http_client.go` (`TryCounts`), `pkg/clients/inference/inference_client_interface.go`
  (`TryCounter`), `pkg/clients/inference/inference_client_impl.go`, `internal/processor/config/config.go`, the chart.

## P7: per-model limits

- **Rule:** a `model_gateways` entry may set `per_endpoint`, and under `aimd` any key of `concurrency.aimd`
  (`enabled`, `min`, `backoff_factor`, `additive_increase` and patch 15's `hook_*` keys). Each unset key keeps
  `concurrency`'s value. An entry that sets `per_endpoint` or any `aimd` key gets its own HTTP client and limiter,
  labelled `<url>#<key>` in metrics and logs. So models behind one URL each get a limiter sized to their own pool, with
  their own floor: a one-pod pool may set `min: 1`. Entries that set neither share as at v1.1.0: identical entries use
  one client and one limiter at `concurrency`'s values.
- **Validation:** each such entry's merged values must pass `concurrency`'s checks (`min` ≤ its `per_endpoint` ≤
  `concurrency.global`, and so on), and the errors name the entry. `global_inference_gateway` refuses both keys.
- **Chart:** each `modelGateways` entry takes `perEndpoint` and an `aimd` block (camelCase keys), each rendered only
  when set.
- **Depends on:** patch 15, whose keys are among the entry's.
- **Files:** `internal/processor/config/config.go` (`AIMDOverrides`, `LimitsFor`, `OwnsLimiter`),
  `pkg/clients/inference/inference_client_resolver.go` (`Limiter`, `ClientLimiter`),
  `internal/processor/worker/worker.go`, the chart.
