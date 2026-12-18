--------------------------- MODULE MCBuckyStream ---------------------------
(* Definitions that only the model checker needs. *)
EXTENDS BuckyStream, TLC

\* Callers of Close are interchangeable.  Safety runs only.
Symmetry == Permutations(Closers)
=============================================================================
