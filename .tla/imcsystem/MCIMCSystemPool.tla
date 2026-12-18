-------------------------- MODULE MCIMCSystemPool --------------------------
(* Definitions that only the model checker needs. *)
EXTENDS IMCSystemPool, TLC

\* Entries, requests and prefixes are interchangeable.  Safety runs only.
Symmetry ==
    Permutations(Entries) \cup Permutations(Jobs) \cup Permutations(Prefixes)
=============================================================================
