---------------------------- MODULE MCPoolEngine ----------------------------
(* Definitions that only the model checker needs. *)
EXTENDS PoolEngine, TLC

\* Every model has the same footprint: the budget holds Budget models.
SizeOne == [k \in Keys |-> 1]

\* Keys and clients are interchangeable.  Safety runs only.
Symmetry == Permutations(Keys) \cup Permutations(Clients)
=============================================================================
