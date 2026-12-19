--------------------------- MODULE IMCSystemPool ---------------------------
(***************************************************************************)
(* A model of the IMC System prefix cache pool in sdk/kronk/model: how an  *)
(* entry is found and pinned for a restore, how a missing prefix is built  *)
(* and published, which entry a build may replace, and what a failed or    *)
(* cancelled build leaves behind.  Manual section 20.6.1 states the rules; *)
(* the invariants at the end of this file are those rules.                 *)
(*                                                                         *)
(* Two kinds of goroutine take part.  A request goroutine plans the        *)
(* request (processIMCTokenPlan, processIMCMediaPlans): it pins a          *)
(* published entry, or notes the boundary at which a missing one can be    *)
(* built.  The single batch-loop goroutine does everything else: it        *)
(* restores from a pinned entry (continueStartSlot) and builds a missing   *)
(* one (snapshotSystemCache, called from advanceIMCPreparationSlot and     *)
(* advanceIMCMediaPreparation).  Both run from start to end inside one     *)
(* batch-loop call.  The variable `loop` names the job whose call the      *)
(* batch loop is in; request goroutines run between any two of its steps,  *)
(* other jobs' batch-loop steps do not.                                    *)
(*                                                                         *)
(* Each action is one step that no other goroutine can observe half-way    *)
(* (one cacheMu section, or one stretch of unlocked work on bytes).  The   *)
(* comment on each action names the Go code it stands for.  When that      *)
(* code changes, change the action with it.                                *)
(*                                                                         *)
(* The content of an entry is the prefix it was built from.  Metadata and  *)
(* bytes agree when they name the same prefix.  A request either has       *)
(* prefix p as its exact, eligible System prefix or it does not; requests  *)
(* without one never touch the pool and are not modelled.                  *)
(*                                                                         *)
(* Left out on purpose: tokens, hashes and templates; the working session  *)
(* the request restores into (IMCPublication.tla models it; here a reader  *)
(* that leaves the pool is done); the planner's "server busy" and failed   *)
(* reset returns (imcReserveRebuild), which come before it looks at the    *)
(* pool and so hold no pin; the resident sequence a slot may still hold,   *)
(* except that it can make a restore unnecessary; a deferred snapshot of   *)
(* the working session (imc_defer.go), which does not touch the pool;      *)
(* pendingH, which is written and read in the same steps as the draft      *)
(* bytes; imcSystemCacheStore, which only allocates an empty store;        *)
(* lastUsed (a build may replace any idle entry, not only the least        *)
(* recently used); restoreCount, snapshotBytes and IMCSystemCaches, which  *)
(* only report; memory accounting (System entries are excluded from        *)
(* reclamation); slots and the queue bound.                                *)
(*                                                                         *)
(* Nobody waits in this protocol.  A planner that meets an entry under     *)
(* construction treats the prefix as missing and plans a build of its own; *)
(* that build finds the marker, or the published entry, and does nothing.  *)
(*                                                                         *)
(* Run:  the command is at the top of each .cfg file                       *)
(***************************************************************************)
EXTENDS Integers, FiniteSets

CONSTANTS
    Entries,                 \* Model.imcSystemCaches; the capacity of the pool
    Jobs,                    \* concurrent requests
    Prefixes,                \* distinct rendered System prefixes
    DraftKV,                 \* TRUE: the drafter keeps its own KV (draftKVExternalizer)
    SerialBatchLoop,         \* TRUE: one batch loop runs restores and builds one at a time
    UnloadWaitsForRequests,  \* TRUE: Unload runs only when no request is in flight
    NoEntry,
    NoJob,
    NoPrefix

ASSUME /\ DraftKV \in BOOLEAN
       /\ SerialBatchLoop \in BOOLEAN
       /\ UnloadWaitsForRequests \in BOOLEAN
       /\ NoEntry \notin Entries
       /\ NoJob \notin Jobs
       /\ NoPrefix \notin Prefixes

VARIABLES
    ent,       \* ent[e]: one imcSystemCache; cacheMu guards all but the bytes
    job,       \* job[j]: one request, from planning until it leaves the pool
    loop,      \* the job whose synchronous section the batch loop is in
    unloaded   \* Model.Unload has closed the stores

vars == <<ent, job, loop, unloaded>>

Content == Prefixes \cup {NoPrefix}

(* The fields of an entry:                                                 *)
(*   tok       cachedTokens: the published prefix, NoPrefix if empty       *)
(*   btok      buildingTokens: the prefix under construction               *)
(*   bytes     kvState: the prefix its committed bytes hold, NoPrefix if   *)
(*             Len() = 0                                                   *)
(*   draft     draftKVState, the same for the drafter's bytes              *)
(*   building  the exclusive rebuild marker                                *)
(*   pins      activeRestores                                              *)
EmptyEntry ==
    [tok |-> NoPrefix, btok |-> NoPrefix, bytes |-> NoPrefix,
     draft |-> NoPrefix, building |-> FALSE, pins |-> 0]

(* The fields of a job:                                                    *)
(*   pc         where the request is                                       *)
(*   kind       "restore": the planner pinned an entry (imcSystemCache);   *)
(*              "build": it found none and set imcSystemBoundaryTokens     *)
(*   pre        the request's System prefix                                *)
(*   ent        the entry it pinned, or the entry it is building           *)
(*   pinned     it holds one count of that entry's activeRestores          *)
(*   cancelled  the request context is done; only a build reads it         *)
IdleJob ==
    [pc |-> "idle", kind |-> "none", pre |-> NoPrefix, ent |-> NoEntry,
     pinned |-> FALSE, cancelled |-> FALSE]

RestorePCs == {"rtarget", "rdraft", "rbad", "rend"}

BuildPCs == {"breset", "bfill", "bdraft", "bpub", "abort", "abort2"}

PCs == {"idle", "queued"} \cup RestorePCs \cup BuildPCs

TypeOK ==
    /\ ent \in [Entries ->
                  [tok : Content, btok : Content, bytes : Content,
                   draft : Content, building : BOOLEAN,
                   pins : 0..Cardinality(Jobs)]]
    /\ job \in [Jobs ->
                  [pc : PCs, kind : {"none", "restore", "build"},
                   pre : Content, ent : Entries \cup {NoEntry},
                   pinned : BOOLEAN, cancelled : BOOLEAN]]
    /\ loop \in Jobs \cup {NoJob}
    /\ unloaded \in BOOLEAN

Init ==
    /\ ent = [e \in Entries |-> EmptyEntry]
    /\ job = [j \in Jobs |-> IdleJob]
    /\ loop = NoJob
    /\ unloaded = FALSE

-----------------------------------------------------------------------------
\* imcFindSystemCache's test: a planner can pin this entry for prefix
\* ent[e].tok.
VisibleIn(E, e) ==
    /\ ~E[e].building
    /\ E[e].tok # NoPrefix
    /\ E[e].bytes # NoPrefix

Visible(e) == VisibleIn(ent, e)

\* The batch loop is between two calls.  With SerialBatchLoop = FALSE the
\* model drops that exclusion, to see what cacheMu alone guarantees.
LoopFree == SerialBatchLoop => loop = NoJob

Enter(j) == loop' = IF SerialBatchLoop THEN j ELSE loop

\* imcReleaseSystemCache.
Unpinned(e) == [ent EXCEPT ![e].pins = @ - 1]

\* The request leaves the pool: chatJob.releaseIMCSystemCache.
Leave(j) ==
    /\ ent' = IF job[j].pinned THEN Unpinned(job[j].ent) ELSE ent
    /\ job' = [job EXCEPT ![j] = IdleJob]

-----------------------------------------------------------------------------
(* The request goroutine. *)

\* processIMCTokenPlan / processIMCMediaPlans, when no working session
\* serves the request.  Both planners first reserve and reset a destination
\* session (imcReserveRebuild, which drops cacheMu for the reset and takes
\* it again), and only then, in the cacheMu section that ends the plan,
\* call imcFindSystemCache, which pins a published entry.  Nothing in the
\* planner can fail after the pin.  With no entry the planner sets
\* imcSystemBoundaryTokens and the request will try to build one.
Plan(j, p) ==
    /\ job[j].pc = "idle"
    /\ ~unloaded
    /\ IF \E e \in Entries : Visible(e) /\ ent[e].tok = p
       THEN \E e \in Entries :
              /\ Visible(e) /\ ent[e].tok = p
              /\ ent' = [ent EXCEPT ![e].pins = @ + 1]
              /\ job' = [job EXCEPT ![j] =
                           [IdleJob EXCEPT !.pc = "queued", !.kind = "restore",
                                           !.pre = p, !.ent = e,
                                           !.pinned = TRUE]]
       ELSE /\ job' = [job EXCEPT ![j] =
                         [IdleJob EXCEPT !.pc = "queued", !.kind = "build",
                                         !.pre = p]]
            /\ UNCHANGED ent
    /\ UNCHANGED <<loop, unloaded>>

\* The request never reaches its restore or its boundary: prepareChat
\* fails, or submit fails and chatStreaming's deferred function runs (both
\* call releaseIMCReservationIfHeld), it is cancelled in the queue or the
\* engine shuts down (failJob), or startSlot fails before continueStartSlot
\* (finishSlot).  A build request that ends here, or whose prefill never
\* stops at the boundary (a resident sequence already reaches past it),
\* builds nothing.
Abandon(j) ==
    /\ job[j].pc = "queued"
    /\ Leave(j)
    /\ UNCHANGED <<loop, unloaded>>

\* The client goes away or the deadline passes.  A build reads the request
\* context in every store call.  For a restore the same event is one of the
\* failures below, so the flag is kept for builds only.
Cancel(j) ==
    /\ job[j].kind = "build"
    /\ ~job[j].cancelled
    /\ job' = [job EXCEPT ![j].cancelled = TRUE]
    /\ UNCHANGED <<ent, loop, unloaded>>

-----------------------------------------------------------------------------
(* The batch loop: a restore from a pinned entry. *)

\* continueStartSlot, the cacheMu section: read the entry's store and its
\* committed length.  An empty store is "imc pure hit stale"; finishSlot
\* releases the pin.
RestoreStart(j) ==
    /\ job[j].pc = "queued" /\ job[j].kind = "restore"
    /\ LoopFree
    /\ IF ent[job[j].ent].bytes = NoPrefix
       THEN Leave(j) /\ UNCHANGED loop
       ELSE /\ job' = [job EXCEPT ![j].pc = "rtarget"]
            /\ Enter(j)
            /\ UNCHANGED ent
    /\ UNCHANGED unloaded

\* continueStartSlot: readIMCSnapshot and StateSeqSetData, outside cacheMu.
\* "skip" is a resident sequence that makes the restore unnecessary
\* (resumeResidentSequence).  "bad" is a failed resident check, a failed
\* read, a read of the wrong length, or a restore that took fewer bytes
\* than the entry holds.  The last two call imcInvalidateReservedSession,
\* which clears the request's working session; a cancelled read does not.
\* The System entry is not touched in any of them.
RestoreTarget(j, outcome) ==
    /\ job[j].pc = "rtarget"
    /\ outcome \in {"ok", "skip", "bad"}
    /\ job' = [job EXCEPT ![j].pc =
                 CASE outcome = "ok"   -> IF DraftKV THEN "rdraft" ELSE "rend"
                   [] outcome = "skip" -> "rend"
                   [] outcome = "bad"  -> "rbad"]
    /\ UNCHANGED <<ent, loop, unloaded>>

\* continueStartSlot: read draftKVState and pendingH under cacheMu, then
\* restoreDraftCheckpoint outside it.  A failed draft restore falls back to
\* the target or fails the request; the entry is not touched either way.
RestoreDraft(j) ==
    /\ job[j].pc = "rdraft"
    /\ job' = [job EXCEPT ![j].pc = "rend"]
    /\ UNCHANGED <<ent, loop, unloaded>>

\* continueStartSlot returns (the deferred releaseIMCSystemCache), or
\* finishSlot after a failed restore.  From here the request prefills its
\* own working session and never looks at the entry again.
RestoreEnd(j) ==
    /\ job[j].pc \in {"rend", "rbad"}
    /\ Leave(j)
    /\ loop' = NoJob
    /\ UNCHANGED unloaded

-----------------------------------------------------------------------------
(* The batch loop: a build at the System boundary. *)

\* imcReserveSystemCache's choice: an entry that is neither being built nor
\* pinned; an empty one first, else any (the least recently used).
Victims ==
    LET free  == {e \in Entries : ~ent[e].building /\ ent[e].pins = 0}
        empty == {e \in free : ent[e].tok = NoPrefix}
    IN  IF empty # {} THEN empty ELSE free

\* snapshotSystemCache: prefill stopped exactly at the System boundary
\* (capAtCheckpoints), then waitForPendingDecode and imcReserveSystemCache,
\* one cacheMu section.  Nothing is reserved when the pending decode
\* failed, when the prefix is under construction, when it is already
\* published, or when every entry is being built or pinned.  Otherwise the
\* victim keeps its published metadata and gets the marker and the new
\* identity.
BuildReserve(j) ==
    LET p == job[j].pre
    IN  /\ job[j].pc = "queued" /\ job[j].kind = "build"
        /\ LoopFree
        /\ IF \/ \E e \in Entries : ent[e].building /\ ent[e].btok = p
              \/ \E e \in Entries : Visible(e) /\ ent[e].tok = p
              \/ Victims = {}
           THEN /\ job' = [job EXCEPT ![j] = IdleJob]
                /\ UNCHANGED <<ent, loop>>
           ELSE \E v \in Victims :
                  /\ ent' = [ent EXCEPT ![v].building = TRUE, ![v].btok = p]
                  /\ job' = [job EXCEPT ![j].pc = "breset", ![j].ent = v]
                  /\ Enter(j)
        /\ UNCHANGED unloaded

\* snapshotSystemCache: targetStore.Reset, outside cacheMu.  With a
\* cancelled context the store refuses and keeps its bytes.
BuildReset(j) ==
    LET e == job[j].ent
    IN  /\ job[j].pc = "breset"
        /\ IF job[j].cancelled
           THEN /\ job' = [job EXCEPT ![j].pc = "abort"]
                /\ UNCHANGED ent
           ELSE /\ ent' = [ent EXCEPT ![e].bytes = NoPrefix]
                /\ job' = [job EXCEPT ![j].pc = "bfill"]
        /\ UNCHANGED <<loop, unloaded>>

\* snapshotSystemCache: imcSnapshotSize, Prepare, StateSeqGetData and
\* Commit.  The store has a length only after Commit, and Prepare and
\* Commit both refuse a cancelled context.  ~ok is a failed synchronize in
\* imcSnapshotSize, or an empty or short extract.
BuildFill(j, ok) ==
    LET e == job[j].ent
    IN  /\ job[j].pc = "bfill"
        /\ IF ok /\ ~job[j].cancelled
           THEN /\ ent' = [ent EXCEPT ![e].bytes = job[j].pre]
                /\ job' = [job EXCEPT ![j].pc = IF DraftKV THEN "bdraft"
                                                ELSE "bpub"]
           ELSE /\ job' = [job EXCEPT ![j].pc = "abort"]
                /\ UNCHANGED ent
        /\ UNCHANGED <<loop, unloaded>>

\* snapshotSystemCache: snapshotDraftCheckpoint.  A missing draft snapshot
\* is logged and the build goes on to publish the target alone.
\*   "ok"    the drafter's bytes are committed
\*   "none"  the snapshot failed (no draft state at the boundary, a short
\*           extract, a refused Commit) and the store is empty: the
\*           deferred Reset ran, or the failure came after Prepare dropped
\*           the length
\*   "kept"  the context was cancelled before Prepare: Prepare refuses, the
\*           deferred Reset refuses, and the store keeps the bytes it had
\*           when the entry was chosen
BuildDraft(j, outcome) ==
    LET e == job[j].ent
    IN  /\ job[j].pc = "bdraft"
        /\ outcome \in {"ok", "none", "kept"}
        /\ outcome = "ok" => ~job[j].cancelled
        /\ outcome = "kept" => job[j].cancelled
        /\ ent' = [ent EXCEPT ![e].draft =
                     CASE outcome = "ok"   -> job[j].pre
                       [] outcome = "none" -> NoPrefix
                       [] outcome = "kept" -> @]
        /\ job' = [job EXCEPT ![j].pc = "bpub"]
        /\ UNCHANGED <<loop, unloaded>>

\* imcPublishSystemCache.  An empty target store aborts.  Otherwise one
\* cacheMu section makes the new identity the published one and clears the
\* marker.  The request goes on with its own prefill.
BuildPublish(j) ==
    LET e == job[j].ent
    IN  /\ job[j].pc = "bpub"
        /\ IF ent[e].bytes = NoPrefix
           THEN /\ job' = [job EXCEPT ![j].pc = "abort"]
                /\ UNCHANGED <<ent, loop>>
           ELSE /\ ent' = IF ent[e].building
                          THEN [ent EXCEPT ![e].tok = ent[e].btok,
                                           ![e].btok = NoPrefix,
                                           ![e].building = FALSE]
                          ELSE ent
                /\ job' = [job EXCEPT ![j] = IdleJob]
                /\ loop' = NoJob
        /\ UNCHANGED unloaded

\* imcAbortSystemCache: Reset both stores, outside cacheMu.  With a
\* cancelled context they refuse and keep their bytes.
BuildAbortStores(j) ==
    LET e == job[j].ent
    IN  /\ job[j].pc = "abort"
        /\ ent' = IF job[j].cancelled THEN ent
                  ELSE [ent EXCEPT ![e].bytes = NoPrefix,
                                   ![e].draft = NoPrefix]
        /\ job' = [job EXCEPT ![j].pc = "abort2"]
        /\ UNCHANGED <<loop, unloaded>>

\* imcAbortSystemCache, the cacheMu section: the entry becomes empty, also
\* when it held a published prefix before the build chose it.
\* snapshotSystemCache returns false; both callers discard that, and the
\* request goes on with its own prefill.
BuildAbortMeta(j) ==
    LET e == job[j].ent
    IN  /\ job[j].pc = "abort2"
        /\ ent' = [ent EXCEPT ![e].tok = NoPrefix, ![e].btok = NoPrefix,
                              ![e].building = FALSE]
        /\ job' = [job EXCEPT ![j] = IdleJob]
        /\ loop' = NoJob
        /\ UNCHANGED unloaded

-----------------------------------------------------------------------------
\* Model.Unload: Close every store.  The metadata is not cleared; the model
\* is not used again.  activeStreams, raised before a request is planned
\* and lowered after it ends, keeps Unload away from requests in flight
\* (Admission.tla models that); UnloadWaitsForRequests = FALSE drops it.
Unload ==
    /\ ~unloaded
    /\ UnloadWaitsForRequests => \A j \in Jobs : job[j].pc = "idle"
    /\ ent' = [e \in Entries |-> [ent[e] EXCEPT !.bytes = NoPrefix,
                                                !.draft = NoPrefix]]
    /\ unloaded' = TRUE
    /\ UNCHANGED <<job, loop>>

\* New requests, cancellation, and requests that end early are up to the
\* environment.
Trouble(j) == Abandon(j) \/ Cancel(j)

\* What the code does next once it is running, whatever the outcome.
Step(j) ==
    \/ RestoreStart(j)
    \/ \E o \in {"ok", "skip", "bad"} : RestoreTarget(j, o)
    \/ RestoreDraft(j) \/ RestoreEnd(j)
    \/ BuildReserve(j) \/ BuildReset(j)
    \/ BuildFill(j, TRUE) \/ BuildFill(j, FALSE)
    \/ \E o \in {"ok", "none", "kept"} : BuildDraft(j, o)
    \/ BuildPublish(j) \/ BuildAbortStores(j) \/ BuildAbortMeta(j)

Next ==
    \/ \E j \in Jobs : Step(j) \/ Trouble(j) \/ \E p \in Prefixes : Plan(j, p)
    \/ Unload

\* Code that has started keeps running, and the batch loop gets to every
\* request: a request that can take its next step again and again does take
\* it.  The real loop visits its slots in turn; without this, new requests
\* could occupy the loop for ever.
Fairness == \A j \in Jobs : SF_vars(Step(j))

Spec == Init /\ [][Next]_vars /\ Fairness

-----------------------------------------------------------------------------
(* Safety.  Each of these must hold in every reachable state. *)

Pinners(e) == {j \in Jobs : job[j].pinned /\ job[j].ent = e}

Builders(e) == {j \in Jobs : job[j].pc \in BuildPCs /\ job[j].ent = e}

\* 20.6.1: "Keep a checkpoint hidden while metadata and bytes disagree."
\* An entry a planner can pin holds the bytes of the prefix it advertises.
VisibleComplete ==
    \A e \in Entries : Visible(e) => ent[e].bytes = ent[e].tok

\* 20.6.1: "The model retains immutable, independently rendered system
\* prefixes in RAM." and "never advance it with user content."  While an
\* entry stays visible its prefix, its bytes and its draft bytes do not
\* change; the only way to change them is to hide the entry first.
Immutable ==
    [][\A e \in Entries : Visible(e) /\ Visible(e)'
                          => /\ ent'[e].tok = ent[e].tok
                             /\ ent'[e].bytes = ent[e].bytes
                             /\ ent'[e].draft = ent[e].draft]_vars

\* 20.6.1: "Protect it while restoring".  A pinned entry is published and
\* is not being rebuilt.
PinnedProtected ==
    \A e \in Entries : ent[e].pins > 0 => Visible(e)

\* The same rule from the reader's side: from the planner's pin to the
\* release, the entry holds the prefix the planner matched, bytes included.
PinnedStable ==
    \A j \in Jobs :
        job[j].pinned => /\ ent[job[j].ent].tok = job[j].pre
                         /\ ent[job[j].ent].bytes = job[j].pre
                         /\ ~ent[job[j].ent].building

\* The same rule as a step: no step evicts, replaces, resets or frees an
\* entry that has active restores.  It also says a reader never becomes a
\* writer of the entry it restores from: 20.6.1, "Readers restore into
\* independent working state."
PinnedUnchanged ==
    [][\A e \in Entries : ent[e].pins > 0
                          => /\ ent'[e].tok = ent[e].tok
                             /\ ent'[e].bytes = ent[e].bytes
                             /\ ent'[e].draft = ent[e].draft
                             /\ ~ent'[e].building]_vars

\* 20.6.1: "Concurrent readers can seed separate working sessions from the
\* same source."  A pin is a count, not ownership: activeRestores is
\* exactly the number of requests that hold a pin, so it never goes
\* negative, no release takes another reader's pin, and it is zero when no
\* request is left.
PinsCounted ==
    \A e \in Entries : ent[e].pins = Cardinality(Pinners(e))

\* A build marker always has the one build that will clear it, and a build
\* always holds its marker: no leaked marker, no second builder of an
\* entry.
MarkerOwned ==
    \A e \in Entries :
        /\ ent[e].building => Cardinality(Builders(e)) = 1
        /\ ~ent[e].building => Builders(e) = {}

\* The pending identity exists exactly while the marker is set, so a
\* finished or failed build leaves none behind.
MarkerClean ==
    \A e \in Entries : ent[e].building <=> ent[e].btok # NoPrefix

\* At most one build of a prefix at a time.
OneBuilderPerPrefix ==
    \A e, f \in Entries :
        e # f /\ ent[e].building /\ ent[f].building
        => ent[e].btok # ent[f].btok

\* The capacity of the pool is the fixed set Entries (TypeOK), and it is
\* not spent twice on one prefix: two visible entries never hold the same
\* prefix.
NoDuplicatePrefix ==
    \A e, f \in Entries :
        e # f /\ Visible(e) /\ Visible(f) => ent[e].tok # ent[f].tok

\* A failed or cancelled build leaves no half-built entry: an entry that is
\* not being built is empty or complete.
IdleEntryWhole ==
    ~unloaded =>
        \A e \in Entries :
            ~ent[e].building /\ ent[e].tok # NoPrefix
            => ent[e].bytes = ent[e].tok

\* 20.6.1: "Missing optional System retention or external save: Preserve
\* valid working state and inference."  This one is not a checked rule.  It
\* holds by construction: snapshotSystemCache only reads the slot's
\* sequence, both callers discard its result, and the model has no step
\* from a build to a failed request.

\* 20.6.1: "pair the earlier hidden state with the correct target and any
\* independent draft state. Reject incomplete pairs before reuse."  The
\* draft bytes of a visible entry are absent or belong to its prefix.
\* The code breaks this; see IMCSystemPoolKnown.cfg.
DraftPaired ==
    \A e \in Entries :
        Visible(e) => ent[e].draft \in {NoPrefix, ent[e].tok}

\* 20.6.1: "Empty or partially restored target snapshot: Fail the request
\* and invalidate the unusable state."  When a request ends because its
\* restore from an entry failed, that entry can no longer be pinned.
\* The code breaks this; see IMCSystemPoolKnown.cfg.
UnusableInvalidated ==
    [][\A j \in Jobs : job[j].pc = "rbad" /\ job'[j].pc = "idle"
                       => ~VisibleIn(ent', job[j].ent)]_vars

-----------------------------------------------------------------------------
(* Liveness.  Checked under Fairness. *)

\* Every restore pin is released.
PinReleased == \A j \in Jobs : job[j].pinned ~> ~job[j].pinned

\* Every build marker is cleared.
MarkerCleared == \A e \in Entries : ent[e].building ~> ~ent[e].building

\* Every request leaves the pool.  No request waits for an entry under
\* construction: the planner plans a build of its own, and that build
\* finds the marker or the published entry and returns.
RequestLeaves == \A j \in Jobs : job[j].pc # "idle" ~> job[j].pc = "idle"
=============================================================================
