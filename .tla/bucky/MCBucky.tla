------------------------------ MODULE MCBucky ------------------------------
(* Definitions that only the model checker needs. *)
EXTENDS Bucky, TLC

\* Init callers, requests and states are interchangeable.  Safety runs only.
Symmetry == Permutations(Inits) \cup Permutations(Requests) \cup Permutations(States)
=============================================================================
