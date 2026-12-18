----------------------------- MODULE MCBatchSeq -----------------------------
(* Definitions that only the model checker needs. *)
EXTENDS BatchSeq, TLC

\* Check the sequence-batch engine and the context-pool fallback in one run.
BothRuntimes == {"batchseq", "pool"}

\* The sequence-batch engine only.
EngineOnly == {"batchseq"}

\* What evaluateSchedule does: every failed decode is fatal.
FatalOnly == {"fatal"}

\* Both branches of processLoop's error handling.
FatalOrRetryable == {"fatal", "retryable"}

\* The branch only a test evaluator reaches: the engine survives.
RetryableOnly == {"retryable"}

\* Requests and pool contexts are interchangeable.  Safety runs only.
Symmetry == Permutations(Requests) \cup Permutations(Contexts)
=============================================================================
