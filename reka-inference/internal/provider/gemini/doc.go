// Package gemini implements Gemini generation with operator-configured model
// routing, a failover API-key pool, and a durable usage/quota ledger.
//
// Keys belong to one configured project and share project/model capacity across
// every replica. Additional keys never multiply quota. HTTP 429 backpressure is
// persisted for the project/model; unavailable keys are skipped without bypassing
// cooldowns. Every actual upstream retry reserves and settles its own invocation.
//
// Known successful usage reconciles matching reservation windows exactly once.
// Interrupted calls retain an explicit unknown outcome and conservative quota
// reservations. Prompts and generated text are never stored in this ledger.
package gemini
