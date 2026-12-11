# Patches carried by this fork

`millicast/llm-d-batch-gateway` keeps Dolby's patches to the batch gateway on the branch `patched/v1.1.0`, which
starts at upstream's tag `v1.1.0` (aa4af7c). `main` stays upstream's. Each patch is one pull request against
`patched/v1.1.0`, with tests that fail without it. Generic patches are proposed upstream once they are stable.

## C3: HTTP/2 health checks, so a dead connection is found within 45 s

- **Rule:** on HTTP/2 the client sends a PING after 30 s with no frame received, and closes the connection if the PING
  isn't answered within 15 s (`http.Transport.HTTP2`'s `SendPingTimeout` and `PingTimeout`). Go leaves the check off
  by default, so a silently dead connection could hold a request until its timeout. The router API asks every caller
  to find a dead connection within 45 s (RC1 §2, erratum 2).
- **Details:** the client already negotiates HTTP/2 over TLS at v1.1.0, because its transport is cloned from Go's
  default. HTTP/1.1 connections get no such check; the router API's HTTP/1.1 alternative (a read timeout of at most
  45 s plus `TCP_USER_TIMEOUT`) is not implemented. No configuration, and no new dependency.
- **Files:** `pkg/clients/http/http_client.go`.
