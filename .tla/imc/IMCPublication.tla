--------------------------- MODULE IMCPublication ---------------------------
(***************************************************************************)
(* A model of how sdk/kronk/model reserves an IMC session, publishes its   *)
(* checkpoint, lends the checkpoint bytes to a restore, and saves it to    *)
(* an optional store.  Manual section 20.6.1 states the rules; the         *)
(* invariants at the end of this file are those rules.                     *)
(*                                                                         *)
(* Two kinds of goroutine take part.  A request goroutine plans the        *)
(* request (processIMCTokenPlan, processIMCMediaTokenPlan) and may drop    *)
(* cacheMu to reset a session or to read the store.  The single batch-loop *)
(* goroutine does everything else.  The variable `loop` names the job      *)
(* whose synchronous section the batch loop is in; request goroutines run  *)
(* between any two of its steps, other jobs' batch-loop steps do not.      *)
(*                                                                         *)
(* Each action is one step that no other goroutine can observe half-way    *)
(* (one cacheMu section, or one stretch of unlocked work on bytes).  The   *)
(* comment on each action names the Go code it stands for.  When that      *)
(* code changes, change the action with it.                                *)
(*                                                                         *)
(* The content of a checkpoint is a number that is never used twice: 0 is  *)
(* "empty", and every build or extension gets the next number.  Metadata   *)
(* and bytes agree when they carry the same number.  A request's text is   *)
(* not modelled: the planner may treat any visible session as a match, or  *)
(* none, because some request exists for each case.                        *)
(*                                                                         *)
(* Left out on purpose: tokens, hashes, templates and media contents; the  *)
(* System prefix pool; memory accounting; which idle session is least      *)
(* recently used (any may be chosen); execution slots and the queue bound; *)
(* model unload; store List and Delete.  A rollback point is only "which   *)
(* writer captured it", not its position.                                  *)
(*                                                                         *)
(* The draft checkpoint (draftKVState) and pendingH are left out too,      *)
(* though they are not written in the same step as the target bytes.       *)
(* finishStartSlot runs snapshotDraftCheckpoint after the target Commit,   *)
(* and it can fail on its own.  If the request is cancelled in between,    *)
(* Prepare and every Reset after it refuse, and the session is published   *)
(* with an empty pendingH over the draft bytes of an earlier prefix.       *)
(* restoreDraftCheckpoint does not adopt such a pair; it clears the draft  *)
(* and keeps the target.  MTP and DSpark need pendingH, and DFlash2 takes  *)
(* the bytes only when they end at the restore position.  Between resets   *)
(* (imcReserveRebuild clears both stores) a session's prefix only grows,   *)
(* so draft bytes that end there were taken at the same prefix.  A stale   *)
(* draft is therefore never used against another prefix.                   *)
(*                                                                         *)
(* Also left out, because no invariant here could tell them apart from     *)
(* steps the model already has:                                            *)
(*   - A resident sequence (resumeResidentSequence, or a resident recovery *)
(*     checkpoint) belongs to the slot.  It is used after the same cacheMu *)
(*     check as a restore and only replaces the restore; the request then  *)
(*     commits, snapshots and publishes as usual.  WriterStart's second    *)
(*     case is that skip.                                                  *)
(*   - The recovery checkpoint (batchgen_resident_recovery.go) is written  *)
(*     by snapshotIMCPartial into the slot's own stores, never into a      *)
(*     session's rollback stores, and takes no cacheMu or reservation.     *)
(*   - The deferred snapshot (imcdefer builds, advanceIMCPreparationSlot): *)
(*     only without a store and without rollback points, it releases the   *)
(*     reservation before imcCommitSession and keeps generating.  The      *)
(*     session is left as the planner found it, exactly as PrepAbort       *)
(*     leaves it; the request's later steps touch no session.              *)
(*                                                                         *)
(* Run:  the command is at the top of each .cfg file                       *)
(***************************************************************************)
EXTENDS Integers, FiniteSets

CONSTANTS
    Sessions,           \* Model.imcSessions
    Jobs,               \* concurrent requests
    MaxContent,         \* bound: checkpoint contents created in one run
    MaxKeys,            \* bound: conversation keys the store ever holds
    MaxRev,             \* bound: highest revision of one conversation
    Persistence,        \* modes to check: FALSE is RAM only, TRUE has a store
    RollbackPoints,     \* TRUE: the architecture keeps rollback points
    NoSession,
    NoJob

ASSUME /\ MaxContent \in Nat \ {0}
       /\ MaxKeys \in Nat
       /\ MaxRev \in Nat
       /\ Persistence \subseteq BOOLEAN /\ Persistence # {}
       /\ RollbackPoints \in BOOLEAN
       /\ NoSession \notin Sessions
       /\ NoJob \notin Jobs

VARIABLES
    ses,      \* ses[s]: one imcSession; cacheMu guards all but bytes
    job,      \* job[j]: one request, from planning to finishSlot
    store,    \* store[k]: the latest saved revision of conversation key k
    keys,     \* conversation keys handed out so far
    next,     \* the last content number handed out
    loop,     \* the job whose synchronous section the batch loop is in
    storage   \* Model.imcStorageEnabled(); fixed for a run

vars == <<ses, job, store, keys, next, loop, storage>>

Keys == 1..MaxKeys

(* The fields of a session:                                                *)
(*   meta       cache.* : the content the metadata describes, 0 if empty   *)
(*   dig        prefixLen and prefixHash: the content they advertise, or 0 *)
(*   bytes      kvState: the content of the committed bytes, 0 if Len()=0  *)
(*   reserved, replacing, restoring : the three flags of the same name     *)
(*   key, rev   stored.Ref: 0 means an identity the store has never seen   *)
(*   conflict   storageConflict                                            *)
(*   rbpos      rollbackPosition > 0: the session offers a rollback point  *)
(*   rb         where the partial state in rollbackState comes from, which *)
(*              the code does not record: "none"; "mine", captured by the  *)
(*              current owner, which has not published yet; "orphan",      *)
(*              captured by a writer that ended without publishing;        *)
(*              "paired", captured and published by one writer             *)
EmptySession ==
    [meta |-> 0, dig |-> 0, bytes |-> 0, reserved |-> FALSE,
     replacing |-> FALSE, restoring |-> FALSE, key |-> 0, rev |-> 0,
     conflict |-> FALSE, rbpos |-> FALSE, rb |-> "none"]

(* The fields of a job:                                                    *)
(*   pc     where the request is                                           *)
(*   kind   what the planner decided                                       *)
(*   sess   chatJob.imcSession; for a fork, the session it borrows from    *)
(*   held   chatJob.imcReservationHeld (also TRUE while the planner holds  *)
(*          a session it is resetting or importing into)                   *)
(*   exp    the metadata the planner saw (the imcExpected fields)          *)
(*   bor    the content of the bytes this job is reading right now; for    *)
(*          an import, the content it loaded from the store                *)
(*   ik, irev  the stored revision an import found                         *)
(*   rbst   chatJob.imcRollbackPosition > 0: this preparation captured a   *)
(*          rollback point and has staged its boundary                     *)
IdleJob ==
    [pc |-> "idle", kind |-> "none", sess |-> NoSession, held |-> FALSE,
     exp |-> 0, bor |-> 0, ik |-> 0, irev |-> 0, rbst |-> FALSE]

PCs == {"idle", "find", "open", "install", "reset", "resetok", "reseterr",
        "queued", "fread", "restore", "invfail", "invfail2", "invcont",
        "invcont2", "prep", "committed", "snap", "pub", "stage", "advance",
        "gen", "saving"}

Kinds == {"none", "exact", "append", "staged", "rebuild", "import", "fork"}

Writers == {"exact", "append", "staged", "rebuild"}

TypeOK ==
    /\ ses \in [Sessions ->
                  [meta : 0..MaxContent, dig : 0..MaxContent,
                   bytes : 0..MaxContent, reserved : BOOLEAN,
                   replacing : BOOLEAN, restoring : BOOLEAN,
                   key : 0..MaxKeys, rev : 0..MaxRev, conflict : BOOLEAN,
                   rbpos : BOOLEAN,
                   rb : {"none", "mine", "orphan", "paired"}]]
    /\ job \in [Jobs ->
                  [pc : PCs, kind : Kinds, sess : Sessions \cup {NoSession},
                   held : BOOLEAN, exp : 0..MaxContent, bor : 0..MaxContent,
                   ik : 0..MaxKeys, irev : 0..MaxRev, rbst : BOOLEAN]]
    /\ store \in [Keys -> [rev : 0..MaxRev, cont : 0..MaxContent]]
    /\ keys \in 0..MaxKeys
    /\ next \in 0..MaxContent
    /\ loop \in Jobs \cup {NoJob}
    /\ storage \in Persistence

Init ==
    /\ ses = [s \in Sessions |-> EmptySession]
    /\ job = [j \in Jobs |-> IdleJob]
    /\ store = [k \in Keys |-> [rev |-> 0, cont |-> 0]]
    /\ keys = 0
    /\ next = 0
    /\ loop = NoJob
    /\ storage \in Persistence

-----------------------------------------------------------------------------
\* The planners' match: an unreserved session with a digest, metadata and
\* committed bytes (matchesPrefixHash and imcTextPrefixMatches).
PlannerMatch(s) ==
    /\ ~ses[s].reserved
    /\ ses[s].dig > 0 /\ ses[s].meta > 0 /\ ses[s].bytes > 0

\* The batch loop's read-only match (borrowIMCTextCheckpoint and
\* imcRollbackMatch): a reserved session qualifies, one being replaced
\* does not.
LoopMatch(s) ==
    /\ ~ses[s].replacing
    /\ ses[s].dig > 0 /\ ses[s].meta > 0 /\ ses[s].bytes > 0

\* imcRebuildSession: an empty session that is neither reserved nor being
\* restored from, else any such session (the least recently used).
Victims(S) ==
    LET free  == {s \in Sessions : ~S[s].reserved /\ ~S[s].restoring}
        empty == {s \in free : S[s].meta = 0}
    IN  IF empty # {} THEN empty ELSE free

\* A bound of the model, not of the code: a request that will create a new
\* content is only planned while a content number is left for it.
WillCreate(j) ==
    /\ job[j].kind \in {"append", "staged", "rebuild", "import"}
    /\ job[j].pc \in {"find", "open", "install", "reset", "resetok",
                      "reseterr", "queued", "restore", "prep", "stage",
                      "advance"}

Budget == next + Cardinality({j \in Jobs : WillCreate(j)}) < MaxContent

\* imcReleaseReservation.  The partial state captured by a writer that never
\* published stays in the session.  Its boundary was staged on the request
\* and ends with it; the session's own rollbackPosition is already 0.
Released(s) ==
    [ses EXCEPT ![s].reserved = FALSE,
                ![s].rb = IF @ = "mine" THEN "orphan" ELSE @]

\* The request ends: failJob or releaseSlot release what it still holds.
Finish(j) ==
    /\ ses' = IF job[j].held THEN Released(job[j].sess) ELSE ses
    /\ job' = [job EXCEPT ![j] = IdleJob]

-----------------------------------------------------------------------------
(* The request goroutine. *)

\* processIMCTokenPlan / processIMCMediaTokenPlan, a resident match: an
\* exact hit, a text append, or a staged media advance.  The session is
\* reserved in the same cacheMu section that found it.
PlanHit(j, s, k) ==
    /\ job[j].pc = "idle"
    /\ k \in {"exact", "append", "staged"}
    /\ k # "exact" => Budget
    /\ PlannerMatch(s)
    /\ ses' = [ses EXCEPT ![s].reserved = TRUE]
    /\ job' = [job EXCEPT ![j] = [IdleJob EXCEPT !.pc = "queued", !.kind = k,
                                    !.sess = s, !.held = TRUE,
                                    !.exp = ses[s].meta]]
    /\ UNCHANGED <<store, keys, next, loop, storage>>

\* A read-only request (imc_readonly), or the planner's automatic rollback
\* fork (imcReadTarget).  It reserves nothing; the source is chosen later
\* on the batch loop.
PlanFork(j) ==
    /\ job[j].pc = "idle"
    /\ job' = [job EXCEPT ![j] = [IdleJob EXCEPT !.pc = "queued",
                                    !.kind = "fork"]]
    /\ UNCHANGED <<ses, store, keys, next, loop, storage>>

\* No resident match.  With a store, imcFindStoredSession reserves a
\* destination and drops cacheMu for the I/O.  Without one, the planner
\* reserves a victim and drops cacheMu to reset its stores.  When every
\* session is reserved or lent out the planner returns "server busy" and
\* nothing changes; the model has no action for that.
PlanMiss(j, v) ==
    /\ job[j].pc = "idle"
    /\ Budget
    /\ v \in Victims(ses)
    /\ ses' = [ses EXCEPT ![v].reserved = TRUE, ![v].replacing = TRUE]
    /\ job' = [job EXCEPT ![j] =
                 [IdleJob EXCEPT !.pc = IF storage THEN "find" ELSE "reset",
                                 !.kind = IF storage THEN "import" ELSE "rebuild",
                                 !.sess = v, !.held = TRUE]]
    /\ UNCHANGED <<store, keys, next, loop, storage>>

\* imcLoadStoredSession: Store.Find.  The summary names one revision.
ImportFind(j) ==
    /\ job[j].pc = "find"
    /\ \/ \E k \in Keys :
            /\ store[k].rev > 0
            /\ job' = [job EXCEPT ![j].pc = "open", ![j].ik = k,
                                  ![j].irev = store[k].rev]
       \/ job' = [job EXCEPT ![j].pc = "install"]
    /\ UNCHANGED <<ses, store, keys, next, loop, storage>>

\* imcOpenStoredSession: Store.Open pins exactly the revision found.  If it
\* was replaced meanwhile, or fails verification, there is no candidate.
ImportOpen(j) ==
    /\ job[j].pc = "open"
    /\ \/ /\ store[job[j].ik].rev = job[j].irev
          /\ job' = [job EXCEPT ![j].pc = "install",
                                ![j].bor = store[job[j].ik].cont]
       \/ job' = [job EXCEPT ![j].pc = "install", ![j].ik = 0, ![j].irev = 0]
    /\ UNCHANGED <<ses, store, keys, next, loop, storage>>

\* imcFindStoredSession after the I/O, and the rest of the planner's cacheMu
\* section.  A loaded conversation replaces the destination unless a
\* resident session already has its key.  Otherwise the destination is
\* given back and the planner reserves a victim to rebuild.
ImportInstall(j) ==
    LET d     == job[j].sess
        k     == job[j].ik
        freed == [ses EXCEPT ![d].reserved = FALSE, ![d].replacing = FALSE]
    IN  /\ job[j].pc = "install"
        /\ IF k # 0 /\ \A s \in Sessions : ses[s].key # k
           THEN \E kd \in {"exact", "append", "staged"} :
                  /\ ses' = [ses EXCEPT ![d] =
                               [EmptySession EXCEPT !.meta = job[j].bor,
                                                    !.dig = job[j].bor,
                                                    !.bytes = job[j].bor,
                                                    !.key = k,
                                                    !.rev = job[j].irev,
                                                    !.reserved = TRUE]]
                  /\ job' = [job EXCEPT ![j] =
                               [IdleJob EXCEPT !.pc = "queued", !.kind = kd,
                                               !.sess = d, !.held = TRUE,
                                               !.exp = job[j].bor]]
           ELSE \E v \in Victims(freed) :
                  /\ ses' = [freed EXCEPT ![v].reserved = TRUE,
                                          ![v].replacing = TRUE]
                  /\ job' = [job EXCEPT ![j] =
                               [IdleJob EXCEPT !.pc = "reset",
                                               !.kind = "rebuild",
                                               !.sess = v, !.held = TRUE]]
        /\ UNCHANGED <<store, keys, next, loop, storage>>

\* resetSessionForRequest, outside cacheMu.  With a cancelled context the
\* stores refuse and keep their bytes.
ResetStores(j, ok) ==
    /\ job[j].pc = "reset"
    /\ ses' = IF ok THEN [ses EXCEPT ![job[j].sess].bytes = 0] ELSE ses
    /\ job' = [job EXCEPT ![j].pc = IF ok THEN "resetok" ELSE "reseterr"]
    /\ UNCHANGED <<store, keys, next, loop, storage>>

\* The planner takes cacheMu again: resetSessionMetadata and
\* imcNewStoredIdentity.  A failed reset gives the session back, empty.
ResetDone(j) ==
    LET v  == job[j].sess
        ok == job[j].pc = "resetok"
    IN  /\ job[j].pc \in {"resetok", "reseterr"}
        /\ ses' = [ses EXCEPT ![v] =
                     [EmptySession EXCEPT !.bytes = ses[v].bytes,
                                          !.restoring = ses[v].restoring,
                                          !.reserved = ok]]
        /\ job' = [job EXCEPT ![j] = IF ok THEN [@ EXCEPT !.pc = "queued"]
                                     ELSE IdleJob]
        /\ UNCHANGED <<store, keys, next, loop, storage>>

\* The request never reaches a slot: submit fails
\* (releaseIMCReservationIfHeld), or it is cancelled in the queue or the
\* engine shuts down (failJob).
Abandon(j) ==
    /\ job[j].pc = "queued"
    /\ Finish(j)
    /\ UNCHANGED <<store, keys, next, loop, storage>>

-----------------------------------------------------------------------------
(* The batch loop. *)

\* restoreReadOnlyIMC: borrowIMCTextCheckpoint or
\* borrowIMCRollbackCheckpoint.  A miss runs without a cache.  A fork's
\* generation touches no session, so the model ends it here.
ForkBorrow(j) ==
    /\ job[j].pc = "queued" /\ job[j].kind = "fork"
    /\ loop = NoJob
    /\ \/ \E s \in Sessions :
            /\ LoopMatch(s)
            /\ ses' = [ses EXCEPT ![s].restoring = TRUE]
            /\ job' = [job EXCEPT ![j].pc = "fread", ![j].sess = s,
                                  ![j].bor = ses[s].bytes]
            /\ loop' = j
       \/ /\ job' = [job EXCEPT ![j] = IdleJob]
          /\ UNCHANGED <<ses, loop>>
    /\ UNCHANGED <<store, keys, next, storage>>

\* restoreReadOnlyIMC: the bytes were copied into the fork's own sequence
\* (or the copy failed); releaseIMCTextCheckpoint.  The source is never
\* invalidated.
ForkRelease(j) ==
    /\ job[j].pc = "fread"
    /\ ses' = [ses EXCEPT ![job[j].sess].restoring = FALSE]
    /\ job' = [job EXCEPT ![j] = IdleJob]
    /\ loop' = NoJob
    /\ UNCHANGED <<store, keys, next, storage>>

\* continueStartSlot, the cacheMu section: the session must still be what
\* the planner saw.  A rebuild has nothing to restore.  A resident sequence
\* (resumeResidentSequence) lets a text request skip the restore.
WriterStart(j) ==
    LET s     == job[j].sess
        k     == job[j].kind
        fresh == /\ ses[s].reserved
                 /\ ses[s].meta = job[j].exp
                 /\ ses[s].bytes > 0
        after == IF k = "exact" THEN "gen" ELSE "prep"
    IN  /\ job[j].pc = "queued" /\ k \in Writers
        /\ loop = NoJob
        /\ IF k = "rebuild"
           THEN /\ job' = [job EXCEPT ![j].pc = "prep"]
                /\ UNCHANGED <<ses, loop>>
           ELSE IF ~fresh
           THEN Finish(j) /\ UNCHANGED loop      \* "imc pure hit stale"
           ELSE \/ /\ job' = [job EXCEPT ![j].pc = "restore",
                                         ![j].bor = ses[s].bytes]
                   /\ loop' = j
                   /\ UNCHANGED ses
                \/ /\ k # "staged"
                   /\ job' = [job EXCEPT ![j].pc = after]
                   /\ UNCHANGED <<ses, loop>>
        /\ UNCHANGED <<store, keys, next, storage>>

\* continueStartSlot: Bytes and StateSeqSetData.  "bad" is an empty or
\* short restore, which invalidates the session and fails the request.
\* "draft" is a failed draft restore, which fails the request only.
Restore(j, outcome) ==
    /\ job[j].pc = "restore"
    /\ outcome \in {"ok", "bad", "draft"}
    /\ CASE outcome = "ok" ->
              /\ job' = [job EXCEPT ![j].pc = IF job[j].kind = "exact"
                                              THEN "gen" ELSE "prep",
                                    ![j].bor = 0]
              /\ loop' = NoJob
              /\ UNCHANGED ses
         [] outcome = "bad" ->
              /\ job' = [job EXCEPT ![j].pc = "invfail", ![j].bor = 0]
              /\ UNCHANGED <<ses, loop>>
         [] outcome = "draft" ->
              /\ Finish(j)
              /\ loop' = NoJob
    /\ UNCHANGED <<store, keys, next, storage>>

\* imcInvalidateReservedSession: resetSessionStores, outside cacheMu.  With
\* a cancelled context the stores refuse and keep their bytes.
InvalidateStores(j, ok) ==
    /\ job[j].pc \in {"invfail", "invcont"}
    /\ ses' = IF ok THEN [ses EXCEPT ![job[j].sess].bytes = 0] ELSE ses
    /\ job' = [job EXCEPT ![j].pc = IF @ = "invfail" THEN "invfail2"
                                    ELSE "invcont2"]
    /\ UNCHANGED <<store, keys, next, loop, storage>>

\* imcInvalidateReservedSession: resetCurrentSessionMetadata under cacheMu.
\* After a failed restore or a late failure the request ends (finishSlot
\* releases).  After a failed snapshot the request goes on generating and
\* keeps the session.
InvalidateMeta(j) ==
    LET s       == job[j].sess
        cleared == [ses EXCEPT ![s].meta = 0, ![s].dig = 0,
                               ![s].rbpos = FALSE, ![s].rb = "none",
                               ![s].reserved = TRUE]
    IN  /\ job[j].pc \in {"invfail2", "invcont2"}
        /\ IF job[j].pc = "invfail2"
           THEN /\ ses' = [cleared EXCEPT ![s].reserved = FALSE]
                /\ job' = [job EXCEPT ![j] = IdleJob]
           ELSE /\ ses' = cleared
                /\ job' = [job EXCEPT ![j].pc = "gen"]
        /\ loop' = NoJob
        /\ UNCHANGED <<store, keys, next, storage>>

\* advanceIMCPreparation: the request is cancelled between two chunks, or a
\* chunk fails to decode.  finishSlot releases; the session is not touched.
PrepAbort(j) ==
    /\ job[j].pc = "prep"
    /\ loop = NoJob
    /\ Finish(j)
    /\ UNCHANGED <<store, keys, next, loop, storage>>

\* snapshotIMCRollback, at a chunk boundary before the last chunk.
\* imcStageRollback clears the session's rollbackPosition before the partial
\* state is overwritten, and stages the new boundary on the request: the
\* session offers no point until this request publishes.  The second case
\* is a drafter whose state is not ready: the old point is dropped and none
\* is captured.
PrepRollback(j) ==
    LET s == job[j].sess
    IN  /\ RollbackPoints
        /\ job[j].pc = "prep" /\ job[j].kind \in {"append", "rebuild"}
        /\ loop = NoJob
        /\ \/ /\ ses[s].rb # "mine"
              /\ ses' = [ses EXCEPT ![s].rbpos = FALSE, ![s].rb = "mine"]
              /\ job' = [job EXCEPT ![j].rbst = TRUE]
           \/ /\ ses[s].rb \notin {"mine", "none"}
              /\ ses' = [ses EXCEPT ![s].rbpos = FALSE, ![s].rb = "none"]
              /\ UNCHANGED job
        /\ UNCHANGED <<store, keys, next, loop, storage>>

\* advanceIMCPreparationSlot / advanceIMCMediaPreparation, the last chunk.
\* A text build or append calls imcCommitSession: new metadata, digest
\* cleared, bytes still the old ones.  A staged advance commits nothing yet.
PrepDone(j) ==
    LET s == job[j].sess
    IN  /\ job[j].pc = "prep"
        /\ loop = NoJob
        /\ IF job[j].kind = "staged"
           THEN /\ job' = [job EXCEPT ![j].pc = "stage"]
                /\ UNCHANGED <<ses, next>>
           ELSE /\ ses' = [ses EXCEPT ![s].meta = next + 1, ![s].dig = 0]
                /\ next' = next + 1
                /\ job' = [job EXCEPT ![j].pc = "committed"]
        /\ loop' = j
        /\ UNCHANGED <<store, keys, storage>>

\* finishStartSlot: waitForPendingDecode or imcSnapshotSize fails after
\* imcCommitSession.  The code calls imcInvalidateReservedSession, then
\* finishSlot releases: the same steps as after a bad restore.
LateFail(j) ==
    /\ job[j].pc = "committed"
    /\ job' = [job EXCEPT ![j].pc = "invfail"]
    /\ UNCHANGED <<ses, store, keys, next, loop, storage>>

\* finishStartSlot: imcCheckpoint.Prepare drops the committed length.  With
\* a cancelled context it refuses, and so does the Reset that follows.
SnapshotPrepare(j, ok) ==
    /\ job[j].pc = "committed"
    /\ ses' = IF ok THEN [ses EXCEPT ![job[j].sess].bytes = 0] ELSE ses
    /\ job' = [job EXCEPT ![j].pc = IF ok THEN "snap" ELSE "invcont"]
    /\ UNCHANGED <<store, keys, next, loop, storage>>

\* finishStartSlot: StateSeqGetData and Commit.  A short extract resets the
\* store instead.
SnapshotFill(j, ok) ==
    LET s == job[j].sess
    IN  /\ job[j].pc = "snap"
        /\ ses' = IF ok THEN [ses EXCEPT ![s].bytes = ses[s].meta] ELSE ses
        /\ job' = [job EXCEPT ![j].pc = IF ok THEN "pub" ELSE "invcont"]
        /\ UNCHANGED <<store, keys, next, loop, storage>>

\* imcPublishSession: the digest returns.  Without a store the reservation
\* ends here; with one it is kept until the save.
\*
\* A boundary this request staged becomes the session's rollbackPosition in
\* the same cacheMu section, paired with its checkpoint.  A request that
\* staged none leaves rollbackPosition alone: an older point stays offered
\* (an append keeps it valid), and partial state left by a writer that never
\* published stays unoffered.
Publish(j) ==
    LET s == job[j].sess
    IN  /\ job[j].pc = "pub"
        /\ ses' = [ses EXCEPT ![s].dig = ses[s].meta,
                              ![s].rbpos = job[j].rbst \/ @,
                              ![s].rb = IF @ = "mine" THEN "paired" ELSE @,
                              ![s].reserved = storage]
        /\ job' = [job EXCEPT ![j] =
                     IF storage THEN [@ EXCEPT !.pc = "gen"]
                     ELSE [IdleJob EXCEPT !.pc = "gen", !.kind = job[j].kind]]
        /\ loop' = NoJob
        /\ UNCHANGED <<store, keys, next, storage>>

\* finishStartSlot, media anchor advance: the snapshot goes into a new,
\* private store.  If it fails the request fails and the session is as the
\* planner found it.
StageFill(j, ok) ==
    /\ job[j].pc = "stage"
    /\ IF ok
       THEN /\ job' = [job EXCEPT ![j].pc = "advance"]
            /\ UNCHANGED <<ses, loop>>
       ELSE /\ Finish(j)
            /\ loop' = NoJob
    /\ UNCHANGED <<store, keys, next, storage>>

\* imcCommitMediaAdvance: one cacheMu section swaps in the staged bytes and
\* the matching metadata and digest.  The reservation is kept until
\* finishSlot.
\*
\* rollbackPosition and the partial state are left as they are.  A text
\* session's point survives a media append (validTextToMediaAnchorSession):
\* the new checkpoint extends the prefix the point was taken from, as an
\* append does, so the point still pairs with it.  The code also never
\* offers it: imcRollbackMatch refuses a session with hasMedia, and only
\* resetCurrentSessionMetadata or an import (both clear rollbackPosition)
\* make a session text-only again.
CommitAdvance(j) ==
    LET s == job[j].sess
    IN  /\ job[j].pc = "advance"
        /\ ses' = [ses EXCEPT ![s].meta = next + 1, ![s].dig = next + 1,
                              ![s].bytes = next + 1]
        /\ next' = next + 1
        /\ job' = [job EXCEPT ![j].pc = "gen"]
        /\ loop' = NoJob
        /\ UNCHANGED <<store, keys, storage>>

\* finishSlot with an error or a cancelled request: no save, release.
GenFail(j) ==
    /\ job[j].pc = "gen"
    /\ loop = NoJob
    /\ Finish(j)
    /\ UNCHANGED <<store, keys, next, loop, storage>>

\* finishSlot after a delivered response.  Without a store, or when
\* imcSaveCompleted has nothing to save, the request ends.  Otherwise
\* imcSaveSnapshot gives the session an identity if it has none, raises its
\* revision under cacheMu and lends the bytes to Store.Save.
\* (The last two conjuncts of the guard are bounds of the model.)
GenDone(j) ==
    LET s == job[j].sess
    IN  /\ job[j].pc = "gen"
        /\ loop = NoJob
        /\ \/ /\ Finish(j)
              /\ UNCHANGED <<keys, loop>>
           \/ /\ storage /\ job[j].held
              /\ ~ses[s].conflict /\ ses[s].meta > 0 /\ ses[s].bytes > 0
              /\ ses[s].rev < MaxRev
              /\ ses[s].key # 0 \/ keys < MaxKeys
              /\ ses' = [ses EXCEPT ![s].key = IF @ = 0 THEN keys + 1 ELSE @,
                                    ![s].rev = @ + 1]
              /\ keys' = IF ses[s].key = 0 THEN keys + 1 ELSE keys
              /\ job' = [job EXCEPT ![j].pc = "saving",
                                    ![j].bor = ses[s].meta]
              /\ loop' = j
        /\ UNCHANGED <<store, next, storage>>

\* Store.Save returns, then releaseSlot.  The store publishes a record
\* whole or not at all, and refuses a revision that is not newer than the
\* one it has (imc.ErrConflict sets storageConflict).  "io" is a failure
\* before publication.
SaveEnd(j, outcome) ==
    LET s == job[j].sess
        k == ses[s].key
    IN  /\ job[j].pc = "saving"
        /\ outcome \in {"ok", "io"}
        /\ IF outcome = "io"
           THEN /\ ses' = Released(s)
                /\ UNCHANGED store
           ELSE IF store[k].rev < ses[s].rev
           THEN /\ store' = [store EXCEPT ![k] = [rev |-> ses[s].rev,
                                                  cont |-> ses[s].bytes]]
                /\ ses' = Released(s)
           ELSE /\ ses' = [Released(s) EXCEPT ![s].conflict = TRUE]
                /\ UNCHANGED store
        /\ job' = [job EXCEPT ![j] = IdleJob]
        /\ loop' = NoJob
        /\ UNCHANGED <<keys, next, storage>>

-----------------------------------------------------------------------------
\* New requests, and whatever makes a request fail, are up to the
\* environment.
Arrive(j) ==
    \/ PlanFork(j)
    \/ \E s \in Sessions : PlanMiss(j, s)
                           \/ \E k \in {"exact", "append", "staged"} : PlanHit(j, s, k)

Trouble(j) ==
    \/ Abandon(j) \/ PrepAbort(j) \/ LateFail(j) \/ GenFail(j)
    \/ ResetStores(j, FALSE) \/ Restore(j, "bad") \/ Restore(j, "draft")
    \/ SnapshotPrepare(j, FALSE) \/ SnapshotFill(j, FALSE)
    \/ StageFill(j, FALSE) \/ SaveEnd(j, "io")

\* What the code does next when nothing goes wrong, including the cleanup
\* it owes after something did.
Step(j) ==
    \/ ImportFind(j) \/ ImportOpen(j) \/ ImportInstall(j)
    \/ ResetStores(j, TRUE) \/ ResetDone(j)
    \/ ForkBorrow(j) \/ ForkRelease(j)
    \/ WriterStart(j) \/ Restore(j, "ok")
    \/ InvalidateStores(j, TRUE) \/ InvalidateStores(j, FALSE)
    \/ InvalidateMeta(j)
    \/ PrepDone(j)
    \/ SnapshotPrepare(j, TRUE) \/ SnapshotFill(j, TRUE) \/ Publish(j)
    \/ StageFill(j, TRUE) \/ CommitAdvance(j)
    \/ GenDone(j) \/ SaveEnd(j, "ok")

Next == \E j \in Jobs : Arrive(j) \/ Step(j) \/ Trouble(j) \/ PrepRollback(j)

\* Code that has started keeps running, and the batch loop gets to every
\* request: a request that can take its next step again and again does take
\* it.  The real loop visits its slots in turn; without this, new requests
\* could occupy the loop for ever.
Fairness == \A j \in Jobs : SF_vars(Step(j))

Spec == Init /\ [][Next]_vars /\ Fairness

-----------------------------------------------------------------------------
(* Safety.  Each of these must hold in every reachable state. *)

Owners(s) == {j \in Jobs : job[j].held /\ job[j].sess = s}

\* A session that some goroutine could match right now: it advertises a
\* digest, is not being replaced, and is either unreserved (any planner) or
\* reserved while the batch loop is between sections (a read-only restore).
Visible(s) ==
    /\ ses[s].dig > 0
    /\ ~ses[s].replacing
    /\ ~ses[s].reserved \/ loop = NoJob

\* 20.6.1: "Keep a checkpoint hidden while metadata and bytes disagree."
\* Whatever can be matched has a digest, metadata and bytes for one content.
PublishedConsistent ==
    \A s \in Sessions :
        Visible(s) => ses[s].meta = ses[s].dig /\ ses[s].bytes = ses[s].dig

\* 20.6.1: "A writer reserves the session across queueing, restore and
\* publication."  Two requests never own one session.
SingleOwner == \A s \in Sessions : Cardinality(Owners(s)) <= 1

\* No reservation outlives its request: a reserved session always has a
\* request that will release it.
ReservationOwned == \A s \in Sessions : ses[s].reserved => Owners(s) # {}

\* Nobody clears a reservation that a request still relies on.
OwnerHoldsReservation ==
    \A j \in Jobs : job[j].held => ses[job[j].sess].reserved

\* Between planning and the first change it makes, a writer finds the
\* session exactly as the planner saw it, so the "stale session" errors in
\* continueStartSlot never fire.
OwnerSeesPlanned ==
    \A j \in Jobs :
        job[j].kind \in Writers /\ job[j].pc \in {"queued", "restore", "prep"}
        => LET s == job[j].sess
           IN  /\ ses[s].meta = job[j].exp
               /\ job[j].exp > 0 => /\ ses[s].dig = job[j].exp
                                    /\ ses[s].bytes = job[j].exp

\* 20.6.1: "A restore borrows committed bytes read-only until the restore
\* finishes.  Exclude reset, import and replacement during that borrow."
\* and "keep the reservation through completion and the synchronous save so
\* borrowed data remains valid."  While a fork restores, a writer restores,
\* or the store saves, the bytes they read stay what they were.  A content
\* number is never reused, so any reset, refill or replacement shows.
BorrowStable ==
    \A j \in Jobs :
        job[j].pc \in {"fread", "restore", "saving"}
        => ses[job[j].sess].bytes = job[j].bor

\* The two guards never overlap: the batch loop does not borrow from a
\* session a request goroutine is replacing, and the reverse.
BorrowExcludesReplace ==
    \A s \in Sessions : ~(ses[s].restoring /\ ses[s].replacing)

\* 20.6.1: "A read-only fork restores into its own sequence and never
\* becomes a writer, even if its source disappears."
ForkNeverOwns == \A j \in Jobs : job[j].kind = "fork" => ~job[j].held

\* 20.6.1: "Failed staged media advance: Fail the advance and preserve the
\* previous published anchor."  Until the swap, the session is untouched.
StagedAdvancePreservesAnchor ==
    \A j \in Jobs :
        job[j].kind = "staged" /\ job[j].pc \in {"queued", "restore", "prep",
                                                 "stage", "advance"}
        => LET s == job[j].sess
           IN  /\ ses[s].meta = job[j].exp
               /\ ses[s].dig = job[j].exp
               /\ ses[s].bytes = job[j].exp

\* 20.6.1: "Empty or partially restored session target snapshot: Fail the
\* request and invalidate the unusable state." and "Incomplete target
\* snapshot during a text build, append or initial media build: Invalidate
\* that working checkpoint."  Once no request holds a session, it is either
\* empty or a complete checkpoint that can be matched; nothing is left
\* half-way, even when the last prefill decode fails after imcCommitSession.
NoUnusableLeftover ==
    \A s \in Sessions :
        ~ses[s].reserved /\ ses[s].meta > 0
        => ses[s].dig = ses[s].meta /\ ses[s].bytes = ses[s].meta

\* 20.6.1: "Rollback point: A RAM-only earlier boundary is usable only with
\* its matching full checkpoint."  A session offers a rollback point only
\* while its partial state is the one a writer captured and then published.
\* State captured by a writer that never published must not become usable
\* under a later writer's checkpoint.
RollbackPaired == \A s \in Sessions : ses[s].rbpos => ses[s].rb = "paired"

\* imcFindStoredSession: "Do not fork a conversation that another slot or
\* import already owns."  Two sessions never carry one stored identity.
NoDuplicateIdentity ==
    \A s, t \in Sessions : s # t /\ ses[s].key # 0 => ses[s].key # ses[t].key

\* 20.6.1: "Publish the complete input, target, compatible draft and media
\* together."  A saved record holds one complete content.
StoredComplete == \A k \in Keys : store[k].rev > 0 <=> store[k].cont > 0

\* 20.6.1: "under a strictly increasing revision", "Stale expected
\* revision: ... Leave the newer publication intact." and "A failed save
\* must not expose partial data."  A stored record changes only together
\* with a higher revision, and a session's own revision never goes back
\* while it keeps its identity.
RevisionsIncrease ==
    [][/\ \A k \in Keys : /\ store'[k].rev >= store[k].rev
                          /\ store'[k].rev = store[k].rev => store'[k] = store[k]
       /\ \A s \in Sessions : ses[s].key # 0 /\ ses'[s].key = ses[s].key
                              => ses'[s].rev >= ses[s].rev]_vars

-----------------------------------------------------------------------------
(* Liveness.  Checked under Fairness. *)

\* Every reservation is released.
ReservationReleased ==
    \A s \in Sessions : ses[s].reserved ~> ~ses[s].reserved

\* Every read-only borrow ends.
BorrowEnds == \A s \in Sessions : ses[s].restoring ~> ~ses[s].restoring

\* Every request ends.  No request waits for a reserved session: the
\* planner skips it and falls back to the store, another session, or
\* "server busy".
RequestEnds == \A j \in Jobs : job[j].pc # "idle" ~> job[j].pc = "idle"
=============================================================================
