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
