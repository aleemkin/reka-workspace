// Package handlers implements REST HTTP request endpoints for Obsidian plugins,
// mobile clients, and local discovery tools.
//
// # Endpoint Groups
//
// Handlers are organized by domain responsibility:
//
//   - Vaults: Vault registration, list, retrieval, and spaced repetition parameter configuration.
//   - Sync: Client file manifest diffing, note batch upload, content hash reconciliation, and rename detection.
//   - Practice: Practice session leasing (StartSession, NextItem), candidate queue ranking, and lease release.
//   - Attempts: Audio take submission (16kHz WAV upload), status long-polling (WaitForAttempt), and dispute flagging.
//   - System: Health probes (/healthz), server metadata, and background job metrics.
package handlers
