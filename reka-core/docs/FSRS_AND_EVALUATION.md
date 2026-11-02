# FSRS-6 Scheduling & Deterministic Evaluation Policy

Reka pairs the state-of-the-art **FSRS (Free Spaced Repetition Scheduler)** memory model with a **pure Go deterministic evaluation policy** that strictly guards against LLM hallucinations, grading inconsistencies, and conceptual contradictions.

---

## 1. Mathematical Formulation of FSRS-6

FSRS models human memory using three primary variables:
- **Retrievability ($R$)**: The probability that the user can successfully recall a concept at time $t$ after review ($0 < R \le 1$).
- **Stability ($S$)**: The time (in days) required for retrievability to decay from 100% to 90%. Higher stability means the memory is more durable.
- **Difficulty ($D$)**: The inherent cognitive complexity of the concept ($1 \le D \le 10$). Higher difficulty causes faster forgetting and slower stability growth.

### Retrievability Formula
The retention curve is modeled as a power function:

$$R(t, S) = \left(1 + \text{FACTOR} \cdot \frac{t}{S}\right)^{-w}$$

Where:
- $\text{FACTOR} = \frac{19}{81} \approx 0.2345679$ (derived such that $R(S, S) = 0.90$ when decay exponent $w = 0.5$).
- $t$ is the elapsed time in days since the last review.

### Optimal Review Interval Calculation
Given a user's desired target retention $r$ (defaulting to 0.90):

$$I(r, S) = \frac{S}{\text{FACTOR}} \left(r^{-1/w} - 1\right)$$

When $r = 0.90$ and $w = 0.5$, $I(0.90, S) = S$.

---

## 2. Parameter Evolution (State Transitions)

When a card is reviewed, the learner receives an integer grade $G \in \{1, 2, 3, 4\}$:
- **1 (Again)**: Memory lapse, complete failure to recall, or contradictory claim.
- **2 (Hard)**: Recalled with significant difficulty or hesitation.
- **3 (Good)**: Clean, accurate recall.
- **4 (Easy)**: Effortless, fluent recall.

### Initial Review ($Reps = 0$)
1. **Initial Stability ($S_0$)**:
   $$S_0(G) = w_{G-1}$$
   *(Default weights: $w_0=0.4, w_1=0.9, w_2=2.3, w_3=10.9$ days)*

2. **Initial Difficulty ($D_0$)**:
   $$D_0(G) = w_4 - e^{w_5 (G - 1)} + 1$$
   clamped to $[1, 10]$.

### Subsequent Reviews ($Reps > 0$)
1. **Difficulty Update**:
   $$D' = D - w_6 (G - 3)$$
   $$D_{\text{mean}} = w_7 D_0(3) + (1 - w_7) D'$$
   clamped to $[1, 10]$.

2. **Stability Update on Successful Recall ($G \in \{2, 3, 4\}$)**:
   $$S' = S \cdot \left(1 + e^{w_8} \cdot (11 - D') \cdot S^{-w_9} \cdot (e^{w_{10}(1 - R)} - 1)\right)$$

3. **Stability Update on Lapse / Forgetting ($G = 1$)**:
   $$S' = w_{11} \cdot (D')^{-w_{12}} \cdot \left((S + 1)^{w_{13}} - 1\right) \cdot e^{w_{14}(1 - R)}$$
   clamped such that $S' \le S$.

---

## 3. Pure Go Deterministic Evaluation Policy

LLMs are prone to hallucinations, grade drift, and rating inflation. Reka never lets an LLM assign the final score or scheduling parameters directly.

Instead, the LLM acts purely as a structured feature extractor, while a **deterministic pure Go policy** (`reka/internal/domain/evaluation`) computes the grade and FSRS parameters.

```mermaid
flowchart TD
    Transcript["Spoken Transcript (from Whisper ASR)"] --> SilenceCheck{"Is Silence / Empty?"}
    SilenceCheck -- Yes --> GradeAgain["Grade = 1 (Again)<br/>Short-circuit: 0ms, 0 tokens"]
    SilenceCheck -- No --> LLMJudge["LLM Rubric Evaluation<br/>(Extracts key points & quotes)"]
    LLMJudge --> QuoteCheck["Anti-Hallucination Quote Verification"]
    QuoteCheck --> ContradictionCheck{"Contradiction Detected?"}
    ContradictionCheck -- Yes --> ForceLapse["Gate: Force Grade = 1 (Again)<br/>Active Misconception Flagged"]
    ContradictionCheck -- No --> ScoreCompute["Compute Weighted Rubric Score<br/>(Verified points / Total points)"]
    ScoreCompute --> DiscreteMap["Map Score to FSRS Grade<br/>1: <0.4 | 2: 0.4-0.7 | 3: 0.7-0.9 | 4: >=0.9"]
    DiscreteMap --> FSRSEngine["FSRS-6 State Transition Engine"]
    FSRSEngine --> UpdateDB["Atomic DB Commit (ReviewLog, Card FSRS)"]
```

### 1. Silence & Short-Circuit Optimization
Before calling any LLM API, the speech pipeline inspects the transcript and VAD metrics:
- If the normalized transcript is empty, contains only filler words, or VAD indicates ambient silence, Reka immediately records a lapse (Grade 1 / Again).
- **Cost**: 0 LLM tokens, 0ms inference delay.

### 2. Strict Anti-Hallucination Quote Verification
When the LLM claims the learner satisfied a key point, it must provide the exact `evidence_quote`.
- Reka strips punctuation, collapses whitespace, and lowercases both the transcript and quote.
- It executes a strict literal check:
  ```go
  if !strings.Contains(normalizedTranscript, normalizedQuote) {
      // REJECTED: LLM hallucinated evidence! Point cannot be awarded.
  }
  ```
- If the quote does not appear verbatim in what the user actually said, the point is dismissed.

### 3. Contradiction Gating
In medical, technical, or legal learning, a confident contradiction (e.g. stating *"mitochondria produce glucose"*) is worse than simple omission.
- If the LLM identifies a factual contradiction, or if a known misconception is triggered, **Contradiction Gating** immediately overrides the score:
  - Final Grade is capped at **1 (Again)**.
  - The card is marked with `active_misconception = 1` and prioritized for immediate re-testing in the next session.

### 4. Discrete Rating Thresholds
The verified rubric score ($0.0 \le \text{score} \le 1.0$) maps deterministically to FSRS grades:

| Verified Score Range | FSRS Grade | Cognitive Status | Action |
| :--- | :--- | :--- | :--- |
| $\text{score} < 0.40$ (or Contradiction) | **1 (Again)** | Lapse / Forgetting | Interval reset to $< 1$ day; card re-queued |
| $0.40 \le \text{score} < 0.70$ | **2 (Hard)** | Partial Recall | Conservative interval growth |
| $0.70 \le \text{score} < 0.90$ | **3 (Good)** | Solid Recall | Standard FSRS interval expansion |
| $\text{score} \ge 0.90$ | **4 (Easy)** | Complete Mastery | Accelerated interval expansion |

---

## 4. Verification & Golden Test Vectors

FSRS calculations are verified by [vector tests](../internal/domain/fsrs/vectors_test.go)
and [scheduler tests](../internal/domain/fsrs/scheduler_test.go); evaluation evidence
has its own [regression tests](../internal/domain/evaluation/evidence_test.go):

- Initial review stability values match mathematical expectations to within $\pm 0.001$.
- Review lapse intervals respect stability floor clamps.
- Zero floating-point drift across sequential reviews.

