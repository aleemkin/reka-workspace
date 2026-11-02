// Package notes implements markdown document parsing, text normalization,
// MinHash locality-sensitive shingling, ATX section partitioning, and concept reconciliation.
//
// All algorithms in this package are pure domain logic operating strictly on
// standard library strings, runes, and byte slices with zero I/O and zero external dependencies.
//
// # Document Processing Pipeline
//
// When a Markdown note from an Obsidian vault is synchronized, it passes through
// several domain processing stages:
//
//  1. Metadata Extraction: Parses YAML frontmatter (tags, aliases, review status)
//     and heading structure (ExtractTitle).
//  2. Content Normalization: Strips frontmatter, HTML comments, code blocks, images,
//     and resolves wikilinks ([[target|alias]] -> alias) into a uniform, lower-case token stream.
//  3. ATX Section Partitioning: Parses hierarchical headings (# through ######) into
//     discrete Section slices with line number offsets and content slices.
//  4. Semantic & Raw Hashing: Computes SHA-256 raw hash (byte-level changes) and
//     normalized semantic hash (whitespace-invariant substantive changes).
//  5. MinHash Locality Sensitive Hashing (LSH): Generates a 64-permutation MinHash signature
//     over overlapping 3-word shingles (word tri-grams). The resulting 256-byte BLOB
//     (64 * uint32 little-endian) provides an unbiased estimator of Jaccard similarity
//     with a standard error of 1 / sqrt(64) = 12.5%, enabling accurate detection of
//     file renames across sync cycles.
//
// # Concept Reconciliation Algorithm
//
// When an updated note revision is ingested, new candidate concepts extracted by the LLM
// are reconciled against previously stored concepts via ReconcileConcepts:
//
//   - If candidate MatchKey matches an existing concept key:
//   - Token Jaccard similarity S is computed between old and new statements:
//   - S >= 0.70 (Minor Change): ActionUpdate ("minor"), statement updated, memory schedule preserved.
//   - 0.35 <= S < 0.70 (Major Change): ActionUpdate ("major"), statement updated, memory schedule reset to new.
//   - S < 0.35 (No Match): Treated as a new concept (ActionCreateNew) with a unique collision-free slug key.
//   - If an existing active concept belonged to a modified section but was not matched
//     in the new extraction, it is marked for retirement (RetiredIDs). Concepts in unchanged
//     sections are preserved without modification.
//
// # Thread Safety
//
// All functions and types in this package are stateless, deterministic, and safe for concurrent use.
package notes
