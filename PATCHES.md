# Patches carried by this fork

`millicast/llm-d-batch-gateway` keeps Dolby's patches to the batch gateway on the branch `patched/v1.1.0`, which
starts at upstream's tag `v1.1.0` (aa4af7c). `main` stays upstream's. Each patch is one pull request against
`patched/v1.1.0`, with tests that fail without it. Generic patches are proposed upstream once they are stable.

## Patch 12: a queue time-out 429 is retried and cuts the limit

- **Rule:** a 429 carrying `x-llm-d-request-dropped-reason: rejected-ttl-expired` (a flow-control queue time-out) is
  retried like any capacity 429. If the last try still gets one, the line ends as a 429 response, like any other
  final 429, so AIMD cuts. Upstream never retries it, writes the line as `batch_expired` and gives AIMD no signal.
- **Kept:** a 503 carrying `rejected-ttl-expired` is still not retried and is still `batch_expired`. llm-d-router
  v1.0.0 never sends that pair: its queue time-out is a 429 with `rejected-ttl-expired`, or a 503 with
  `rejected-no-endpoints` when the pool has no endpoints.
- **Output:** such a line is now an error-file line with `response.status_code` 429 and the router's body, where
  upstream writes `error.code` `batch_expired`. It still counts as failed.
- **Files:** `pkg/clients/http/http_client.go`, `internal/processor/pipeline/dispatcher_direct.go`.
- **Not updated:** the end-to-end flow-control tests in `test/e2e/` (`doTestTTLShedding`,
  `doTestPriorityBandInteraction`, `doTestAIMDTTLSheddingAndIsolation`) still expect upstream's `batch_expired`
  lines. They need a Kind cluster and run only in upstream's workflow for pull requests to `main` and `release-*`.
