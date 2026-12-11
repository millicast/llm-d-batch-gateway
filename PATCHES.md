# Patches carried by this fork

`millicast/llm-d-batch-gateway` keeps Dolby's patches to the batch gateway on the branch `patched/v1.1.0`, which
starts at upstream's tag `v1.1.0` (aa4af7c). `main` stays upstream's. Each patch is one pull request against
`patched/v1.1.0`, with tests that fail without it. Generic patches are proposed upstream once they are stable.

## C1: `x-attempt` on each try

- **Rule:** every try carries `x-attempt: <n>`, its number: 1 on the first send, raised by 1 on each retry, so 1 to 6
  with `max_retries` 5. The router API asks it of every caller (RC1 §4), so that hosts count a request's retries
  once. Upstream sends no such header.
- **Details:** set in a resty `OnBeforeRequest` hook from the request's attempt count, on every client, including one
  without retries, which sends `1`. It replaces a pass-through `x-attempt`. No configuration.
- **Files:** `pkg/clients/http/http_client.go`.
