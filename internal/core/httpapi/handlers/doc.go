// Package handlers implements HTTP endpoints for Obsidian and API clients.
//
// # Endpoint Groups
//
// Handlers are organized by domain responsibility:
//
//   - Vaults: Vault registration, list, retrieval, and spaced repetition parameter configuration.
//   - Sync: Client file manifest diffing, note batch upload, content hash reconciliation, and rename detection.
//   - Practice: Pending question acquisition/resumption, explicit skip, and candidate ranking.
//   - Attempts: Audio submission, status polling, evaluation results, and dispute flagging.
package handlers
