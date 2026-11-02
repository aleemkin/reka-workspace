// Package worker implements durable asynchronous background job handlers
// for concept ingestion, question synthesis, and oral attempt evaluation.
//
// # Worker Handlers
//
// Background handlers register with the jobs.Runner to process specific job kinds:
//
//  1. Ingestion Worker (HandleExtractCard): Ingests updated Markdown card notes,
//     invokes the LLM extraction task, normalizes extracted concept statements,
//     and executes ReconcileConcepts against previous concept revisions.
//  2. Prompt Worker (HandleGenerateQuestions): Evaluates concept pools lacking sufficient
//     question coverage and invokes the LLM question generation task to produce multi-angle
//     prompts and rubric criteria.
//  3. Evaluation Worker (HandleEvaluateAttempt): Retrieves attempt audio/transcripts,
//     invokes the LLM semantic judge to extract rubric evidence citations, and applies
//     the deterministic evaluation policy (Apply) to finalize FSRS ratings and review logs.
//
// # Concurrency & Lifecycle
//
// Handlers are executed concurrently by worker goroutines managed by jobs.Runner.
// All handlers respect context cancellation and maintain periodic heartbeats.
package worker
