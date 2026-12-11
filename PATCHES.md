# Patches carried by this fork

`millicast/llm-d-batch-gateway` keeps Dolby's patches to the batch gateway on the branch `patched/v1.1.0`, which
starts at upstream's tag `v1.1.0` (aa4af7c). `main` stays upstream's. Each patch is one pull request against
`patched/v1.1.0`, with tests that fail without it. Generic patches are proposed upstream once they are stable.

## C2: `x-turn-id` from the line's `custom_id`

- **Rule:** every request carries `x-turn-id` set to the line's `custom_id`, replacing a pass-through `x-turn-id` in
  any letter case. When the `custom_id` isn't 1-128 printable ASCII characters with no leading or trailing space (the
  router API's limit, and what a header can carry), the line's request ID is sent instead; that ID is stable per batch
  and `custom_id`. The router API asks it of every caller (RC1 §4).
- **Details:** set where each line's headers are built, so both dispatchers send it. No configuration.
- **Files:** `internal/processor/worker/source_planfile.go`.
