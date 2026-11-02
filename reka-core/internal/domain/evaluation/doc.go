// Package evaluation implements deterministic answer grading, evidence verification,
// and rubric scoring for learner retrieval practice attempts.
//
// # Core Philosophy
//
// In Reka, Large Language Models (LLMs) are treated as untrusted semantic parsers.
// LLMs can hallucinate citations, exhibit grader drift, and produce non-deterministic
// scores. Therefore, Reka strips the LLM of final grading authority:
//
//   - The LLM acts solely as a semantic extractor: proposing candidate rubric verdicts
//     and citing verbatim evidence quotes from the learner's transcript.
//   - Pure Go policy evaluates the evidence: every cited quote is verified against the
//     physical transcript via exact matching and fuzzy Levenshtein sliding-window search.
//   - Contradiction gating, required rubric points, discrete FSRS grade assignment
//     (Again, Hard, Good, Easy), and misconception tagging are executed deterministically
//     in pure Go with zero external dependencies and zero I/O.
//
// # Deterministic Evaluation Pipeline
//
// Function Apply executes a multi-stage deterministic evaluation pipeline:
//
//  1. Silence / No-Answer Short-Circuit: If speech duration < 400ms or NoAnswer is flagged
//     with zero evidence points, the attempt immediately receives OverallNoAnswer and Rating Again (1).
//  2. Anti-Hallucination Evidence Verification: Every quote claimed as evidence for a "hit" or
//     "partial" verdict must appear in the normalized transcript (exact match or sliding-window
//     similarity >= 0.85). Fabricated quotes are downgraded to "miss" and flagged for human review.
//  3. Contradiction Verification: Purported contradiction quotes are validated against the transcript.
//     Valid contradictions gate the maximum achievable verdict at OverallPartiallyCorrect.
//  4. Weighted Rubric Coverage: Computes normalized coverage:
//     Coverage = Σ(weight_i * credit_i) / Σ(weight_i)
//     where hit = 1.0 credit, partial = 0.5 credit, and miss = 0.0 credit.
//  5. Required-Point Gating: Failing any point marked Required caps the overall verdict at OverallIncorrect.
//  6. FSRS Grade Mapping:
//     - OverallCorrect -> Good (3); elevated to Easy (4) if learner confidence was "Sure" and coverage is 100%.
//     - OverallPartiallyCorrect -> Hard (2).
//     - OverallIncorrect / NoAnswer -> Again (1).
//  7. Misconception & Calibration Analysis: Identifies overconfident errors (learner answered "Sure" but failed).
//  8. Borderline Review Triggering: Automatically flags attempts within +/-5% of score boundaries.
//
// # Thread Safety
//
// All functions and types in this package are stateless, immutable, and safe for concurrent
// execution across multiple goroutines.
package evaluation
