# Local validation

The plugin is implemented against Core's actual APIs. Validation uses local fixtures and does not constitute a live deployment or installed Obsidian/Android verification.

| Check | Coverage |
| --- | --- |
| `npm run build` | Strict TypeScript, browser-compatible CommonJS bundle, only Obsidian external at runtime |
| `npm test` | 24 tests pass: API origin/timeout/pagination safeguards, old-server capability gate, PKCE reference vector and callback binding, session expiry/logout races, incremental publishing, private scopes/opt-outs, UTF-8 limits, stale previews, per-item rejection/conflicts, lost response recovery, managed-path archives, moves/collisions/in-flight rename races and upload bounds |
| `npm run test:core` | Actual TypeScript Auth/Publisher against Core and disposable PostgreSQL; upstream Google faked; account isolation, content, enrollment, moves and lifecycle |
| Core HTTP/sync suites with `go test -race`, including `REKA_TEST_OBSIDIAN=1` | Pass against disposable PostgreSQL; omission/explicit enrollment transitions covered |
| `go vet ./reka-core/...` and architecture check | Pass |
| Deployment Python suite | All 30 tests pass; dependency directories are excluded from portable source copies |

Real Google consent, OS browser-to-Obsidian handoff, device-specific secret storage and visibility/resume behavior still need an installed-app check. The host Obsidian CLI reported no running Obsidian application. No real vault was accessed or uploaded, and no provider calls or deployment were made.
