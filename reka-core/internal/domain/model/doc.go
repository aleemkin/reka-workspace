// Package model defines core domain primitives, time abstractions, unique identifier
// generators, entities, and enumerations for Reka.
//
// # Pedagogical & Domain Hierarchy
//
// Reka models knowledge acquisition, memory retention, and oral practice through
// a structured 10-tier domain entity hierarchy:
//
//  1. Vault: A user's personal knowledge repository (e.g. an Obsidian directory).
//  2. Note (formerly "Card"): A physical Markdown document within the vault (e.g. "Physics/Entropy.md").
//     Contains frontmatter, title, relative path, and content revisions.
//  3. NoteRevision: An immutable historical snapshot of a note's text, semantic hash, and MinHash.
//  4. Concept: An atomic, speakable unit of knowledge (<= 60 words) extracted from a note.
//     Each note yields 1..N concepts to enforce the minimum information principle in spaced repetition.
//  5. MemorySchedule (formerly "ConceptSchedule"): The cognitive memory consolidation state
//     computed by the FSRS algorithm (stability S, difficulty D, retrievability R, next due date).
//  6. Prompt (formerly "Question"): A conversational question crafted to test one or more concepts
//     from varying cognitive angles (explanation, contrast, scenario, edge-case) with a weighted rubric.
//  7. OralAttempt (or ReviewAttempt): An interactive oral or typed retrieval attempt by the learner.
//  8. AudioTake: A 16kHz WAV recording submitted during a review attempt.
//  9. Evaluation: The LLM Judge's verdict, rubric evidence citations, and deterministic FSRS rating.
//  10. ReviewLog: An immutable audit ledger recording every spaced repetition repetition.
//
// # Domain Primitives
//
//   - Clock: Abstracts wall-clock time so spaced repetition tests can simulate days/months of decay deterministically.
//   - IDGen: Generates 26-character Crockford Base32 Universally Unique Lexicographically Sortable Identifiers (ULID).
//     ULIDs start with a 48-bit timestamp, allowing chronological ordering and cursor pagination directly on primary keys.
package model
