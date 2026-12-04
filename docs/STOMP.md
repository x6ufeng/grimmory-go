# STOMP / WebSocket (`/ws`)

Grimmory Go speaks a **compatible subset** of STOMP 1.1/1.2 over a raw WebSocket at `/ws`, enough for the Angular `@stomp/rx-stomp` client.

## Supported

- Client: `CONNECT`/`STOMP`, `SUBSCRIBE`, `UNSUBSCRIBE`, `DISCONNECT`
- Server: `CONNECTED`, `MESSAGE`
- Auth: `Authorization: Bearer <access token>` on CONNECT headers (same as the original app)
- Destinations and fan-out rules:
  - `/user/queue/task-progress` — library scan (and similar) progress; **initiating user only** (matches original `NotificationService.sendMessage`). If no initiator is known, falls back to admin / manageLibrary.
  - `/user/queue/book-add` — new imports; **library-filtered** (admin or assigned library)
  - `/user/queue/book-update` / `/user/queue/book-metadata-update` — metadata/path changes; **library-filtered**
  - `/user/queue/books-cover-update` — cover changes; **library-filtered**
  - `/user/queue/books-remove` — deletions; each user receives only IDs in libraries they can access
  - `/user/queue/book-metadata-batch-progress` — refresh job; **initiating user only**
  - `/user/queue/bookdrop-file` — bookdrop summary; **admin / manageLibrary / accessBookdrop**
  - `/user/queue/session-revoked` — targeted with `SendJSONToUser`
  - `/user/queue/log` — info lines (paired with book-add for assignees)

## Heart-beats and SockJS

The Angular client uses a raw `brokerURL` WebSocket (not SockJS) with `heartbeatIncoming: 0` and `heartbeatOutgoing: 20000`. The server advertises `heart-beat: 0,0` on `CONNECTED`, so it does not require or emit heart-beats; client newline heartbeats are ignored safely. Reconnect is handled by rx-stomp.

SockJS is **not** implemented: the current `/ws` endpoint already satisfies the Angular client used by Grimmory.

## Not a full Spring broker

- No SockJS
- `SEND` from clients is ignored
- Heart-beats advertised as `0,0` (see above)

This is intentional: a full embedded broker would be large. Expand destinations as features need them.
