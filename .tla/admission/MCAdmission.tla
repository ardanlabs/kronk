---------------------------- MODULE MCAdmission ----------------------------
(* Definitions that only the model checker needs. *)
EXTENDS Admission, TLC

\* Requests are interchangeable.  Safety runs only.
Symmetry == Permutations(Requests)
=============================================================================
