-------------------------- MODULE MCIMCPublication --------------------------
(* Definitions that only the model checker needs. *)
EXTENDS IMCPublication, TLC

\* Check the RAM-only mode and the mode with a store in one run.
BothModes == {FALSE, TRUE}

\* The mode with a store only.
StoreOnly == {TRUE}

\* Sessions and requests are interchangeable.  Safety runs only.
Symmetry == Permutations(Sessions) \cup Permutations(Jobs)
=============================================================================
