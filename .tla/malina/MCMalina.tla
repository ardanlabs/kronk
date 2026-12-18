------------------------------ MODULE MCMalina ------------------------------
(* Definitions that only the model checker needs. *)
EXTENDS Malina, TLC

\* Requests and workers are interchangeable.  Safety runs only.
Symmetry == Permutations(Requests) \cup Permutations(Workers)
=============================================================================
