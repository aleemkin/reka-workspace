# HTTP streaming protocols

The [OpenAPI contract](openapi.yaml) defines the requests for tutor replies and synthesized speech. Both endpoints require the Reka bearer token.

## Tutor chat

`POST /api/v1/chats/{id}/messages` accepts a JSON object with `id` and `content`. Reuse the message ID when retrying the same send so the server can replay a saved answer. A successful stream uses `text/event-stream`. Each event has an `event` field and a JSON `data` field, followed by a blank line.

| Event | JSON data | Meaning |
| --- | --- | --- |
| `ready` | `{"id":"message-id"}` | The server accepted the message |
| `delta` | `{"text":"reply text"}` | Append text to the displayed reply |
| `heartbeat` | `{"waiting":true}` | The request is still active |
| `done` | `{"id":"answer-id"}` | The reply was saved |
| `error` | `{"code":"chat_unavailable"}` | The stream failed with a service error code |

Errors before the stream starts use the HTTP status and a JSON error body. Treat a connection that ends before `done` as an interrupted reply.

## Read-aloud

`GET /api/v1/attempts/{id}/speech?kind=question` returns a `revision` for the selected voice and content. Use `kind=feedback` for the saved spoken evaluation.

`POST /api/v1/attempts/{id}/speech` accepts `{"kind":"question"}` or `{"kind":"feedback"}`. It streams `application/x-ndjson` with one JSON record per line.

1. `{"revision":"..."}` identifies the generated audio.
2. `{"audio":"..."}` carries the next Base64-encoded segment of the WAV file. Concatenate the decoded bytes in order.
3. `{"done":true}` marks successful completion.

An HTTP `429` before streaming includes `Retry-After`. A stream that ends before the completion record carries incomplete audio. Voice previews return `audio/wav` directly.
