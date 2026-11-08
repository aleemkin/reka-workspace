// Package notes implements format-independent text normalization, raw and
// whitespace-normalized hashing, MinHash relinking, and concept reconciliation.
// The original document is preserved for whole-document LLM extraction and quotes.
// Sync opt-out directives are explicit controls, not extraction structure.
// All algorithms are deterministic and perform no I/O.
package notes
