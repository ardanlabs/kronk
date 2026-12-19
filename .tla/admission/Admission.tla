----------------------------- MODULE Admission -----------------------------
(***************************************************************************)
(* A model of one Kronk handle: admission of requests and unload.          *)
(* The code is sdk/kronk/admission.go, sdk/kronk/concurrency.go and        *)
(* Unload in sdk/kronk/kronk.go, plus the part of sdk/kronk/model that     *)
(* counts active streams (Model.chatStreaming, batchEngine.finishSlot and  *)
(* failJob, Model.Unload).  Manual section 20.5.3 states the rules; the    *)
(* invariants at the end of this file are those rules.                     *)
(*                                                                         *)
(* Each action is one step that the Go code performs without another       *)
(* goroutine being able to observe a half-way state (one mutex section,    *)
(* one atomic operation, one channel operation).  The comment on each      *)
(* action names the Go code it stands for.  When that code changes,        *)
(* change the action with it.                                              *)
(*                                                                         *)
(* Two shapes of request are modelled:                                     *)
(*   "sync"    nonStreaming: Chat, Embeddings, Rerank, Tokenize, Decision, *)
(*             Speech and the non-streaming Response.  The permit is       *)
(*             released by a defer when the call returns or panics.        *)
(*   "stream"  streaming and streamingWith: ChatStreaming and              *)
(*             ResponseStreaming.  A goroutine forwards the model's        *)
(*             channel to the caller's and releases the permit when it     *)
(*             ends.  The model's own stream is counted separately, in     *)
(*             Model.activeStreams, and can outlive that goroutine.        *)
(*                                                                         *)
(* Left out on purpose: what a request computes, the content and number    *)
(* of messages (a blocked send is a state, not a full buffer), wall-clock  *)
(* time (a timeout is an action that may happen at any moment it is        *)
(* armed), the model-level counter for sync requests (it is nested inside  *)
(* the permit), the batch engine's queue and slots, and a handle with no   *)
(* batch engine.  For an embedding or rerank model, Model.Unload can only  *)
(* time out while a stream is still counted.  For a speech model it can    *)
(* also fail in speechEngine.stop when its context ends first: the speech  *)
(* engine is then closed for good while the model is marked loaded again,  *)
(* which is a second way into the dead handle of MarkedMeansFreed.  A      *)
(* request identity is not reused while the model still runs the stream    *)
(* of its previous use.                                                    *)
(*                                                                         *)
(* Run:  the command is at the top of Admission.cfg and AdmissionLive.cfg  *)
(***************************************************************************)
EXTENDS Integers, FiniteSets

CONSTANTS
    Requests,        \* concurrent callers of one handle
    Capacity,        \* cap(krn.admissionCh)
    AbandonCancels,  \* TRUE: a consumer that stops reading also cancels its context
    StartCanPanic,   \* TRUE: the call that starts a stream may panic on the caller's goroutine
    ProcessCanPanic  \* TRUE: the forwarding goroutine may panic (streamProcessor.Process)

ASSUME /\ Capacity \in Nat \ {0}
       /\ AbandonCancels \in BOOLEAN
       /\ StartCanPanic \in BOOLEAN
       /\ ProcessCanPanic \in BOOLEAN

VARIABLES
    permits,    \* len(krn.admissionCh)
    active,     \* Kronk.activeStreams
    mActive,    \* Model.activeStreams
    flag,       \* Kronk.shutdownFlag
    freed,      \* Model.Unload has freed the native context
    upc,        \* where Unload is
    expired,    \* the context given to Unload is done
    ures,       \* what the last Unload returned
    pc,         \* pc[r]: where request r is
    shape,      \* shape[r]: "sync" or "stream"
    cancelled,  \* cancelled[r]: the request's context is done
    gone,       \* gone[r]: the consumer has stopped reading the stream
    mstream     \* mstream[r]: the model runs a stream for r (counted in mActive)

vars == <<permits, active, mActive, flag, freed, upc, expired, ures,
          pc, shape, cancelled, gone, mstream>>

handleVars == <<flag, freed, upc, expired, ures>>

\* Requests that own a permit: admitted, and not yet at the receive in
\* releaseAdmission.  A stream that was returned to its caller is among them.
Holders == {r \in Requests : pc[r] \in {"run", "stream", "blocked", "rel"}}

\* Requests between activeStreams.Add(1) and activeStreams.Add(-1).
Counted == {r \in Requests : pc[r] \in {"wait", "run", "stream", "blocked", "rel", "dec"}}

\* Requests for which code that uses the native context may be running.
NativeWork(r) == (shape[r] = "sync" /\ pc[r] = "run") \/ mstream[r]

TypeOK ==
    /\ permits \in 0..Capacity
    /\ active \in 0..Cardinality(Requests)
    /\ mActive \in 0..Cardinality(Requests)
    /\ flag \in BOOLEAN
    /\ freed \in BOOLEAN
    /\ upc \in {"idle", "wait", "model"}
    /\ expired \in BOOLEAN
    /\ ures \in {"none", "ok", "already", "busy", "model"}
    /\ pc \in [Requests -> {"idle", "enter", "wait", "run", "stream", "blocked",
                            "rel", "dec", "panicked"}]
    /\ shape \in [Requests -> {"sync", "stream"}]
    /\ cancelled \in [Requests -> BOOLEAN]
    /\ gone \in [Requests -> BOOLEAN]
    /\ mstream \in [Requests -> BOOLEAN]

Init ==
    /\ permits = 0
    /\ active = 0
    /\ mActive = 0
    /\ flag = FALSE
    /\ freed = FALSE
    /\ upc = "idle"
    /\ expired = FALSE
    /\ ures = "none"
    /\ pc = [r \in Requests |-> "idle"]
    /\ shape = [r \in Requests |-> "sync"]
    /\ cancelled = [r \in Requests |-> FALSE]
    /\ gone = [r \in Requests |-> FALSE]
    /\ mstream = [r \in Requests |-> FALSE]

-----------------------------------------------------------------------------
\* Request r is over: it is idle again.  Its context stays in the model for
\* as long as the model's stream, which reads the same context, is running.
Leave(r) ==
    /\ pc' = [pc EXCEPT ![r] = "idle"]
    /\ gone' = [gone EXCEPT ![r] = FALSE]
    /\ cancelled' = [cancelled EXCEPT ![r] = mstream[r] /\ @]

\* A caller invokes an operation and reaches krn.shutdown.Lock in
\* acquireAdmission.
Call(r, s) ==
    /\ pc[r] = "idle"
    /\ ~mstream[r]
    /\ shape' = [shape EXCEPT ![r] = s]
    /\ pc' = [pc EXCEPT ![r] = "enter"]
    /\ UNCHANGED <<permits, active, mActive, handleVars, cancelled, gone, mstream>>

\* acquireAdmission, the mutex section: refuse an unloaded handle, else
\* activeStreams.Add(1).  Unload holds the same mutex for its whole wait, and
\* Lock does not look at the request's context.
Enter(r) ==
    /\ pc[r] = "enter"
    /\ upc # "wait"
    /\ IF flag
       THEN Leave(r) /\ UNCHANGED active
       ELSE /\ active' = active + 1
            /\ pc' = [pc EXCEPT ![r] = "wait"]
            /\ UNCHANGED <<cancelled, gone>>
    /\ UNCHANGED <<permits, mActive, handleVars, shape, mstream>>

\* acquireAdmission, the select: krn.admissionCh <- struct{}{}.
Admit(r) ==
    /\ pc[r] = "wait"
    /\ permits < Capacity
    /\ permits' = permits + 1
    /\ pc' = [pc EXCEPT ![r] = "run"]
    /\ UNCHANGED <<active, mActive, handleVars, shape, cancelled, gone, mstream>>

\* acquireAdmission, the select: <-admissionCtx.Done() because the caller's
\* context is done, then activeStreams.Add(-1).
WaitCancel(r) ==
    /\ pc[r] = "wait"
    /\ cancelled[r]
    /\ active' = active - 1
    /\ Leave(r)
    /\ UNCHANGED <<permits, mActive, handleVars, shape, mstream>>

\* acquireAdmission, the select: <-admissionCtx.Done() because the admission
\* timeout fired (ErrAdmissionTimeout), then activeStreams.Add(-1).
WaitTimeout(r) ==
    /\ pc[r] = "wait"
    /\ active' = active - 1
    /\ Leave(r)
    /\ UNCHANGED <<permits, mActive, handleVars, shape, mstream>>

\* nonStreaming: f(mdl) returns a result or an error, or panics.  The
\* deferred releaseAdmission runs in all three cases.
SyncReturn(r) ==
    /\ pc[r] = "run"
    /\ shape[r] = "sync"
    /\ pc' = [pc EXCEPT ![r] = "rel"]
    /\ UNCHANGED <<permits, active, mActive, handleVars, shape, cancelled, gone, mstream>>

\* streaming and streamingWith: lch, err := f(mdl), which is
\* Model.chatStreaming up to its return.
\*   - It returns a channel: Model.activeStreams.Add(1) happened and the
\*     forwarding goroutine starts.  The caller now has the stream.
\*   - It returns an error: the model counted up and down again, and the
\*     wrapper calls releaseAdmission.
\*   - It panics: there is no defer between acquireAdmission and f(mdl), so
\*     nothing releases the permit or the count.
StreamStart(r) ==
    /\ pc[r] = "run"
    /\ shape[r] = "stream"
    /\ \/ /\ mstream' = [mstream EXCEPT ![r] = TRUE]
          /\ mActive' = mActive + 1
          /\ pc' = [pc EXCEPT ![r] = "stream"]
       \/ /\ pc' = [pc EXCEPT ![r] = "rel"]
          /\ UNCHANGED <<mActive, mstream>>
       \/ /\ StartCanPanic
          /\ pc' = [pc EXCEPT ![r] = "panicked"]
          /\ UNCHANGED <<mActive, mstream>>
    /\ UNCHANGED <<permits, active, handleVars, shape, cancelled, gone>>

\* The model ends its stream: Model.activeStreams.Add(-1) and close of the
\* model's channel, in batchEngine.finishSlot (completeSlot), failJob, or the
\* deferred function in Model.chatStreaming when submit failed.  It happens
\* when generation ends, when the batch loop sees the context done, or when
\* drainSlots runs.
ModelFinish(r) ==
    /\ mstream[r]
    /\ mstream' = [mstream EXCEPT ![r] = FALSE]
    /\ mActive' = mActive - 1
    /\ cancelled' = [cancelled EXCEPT ![r] = pc[r] # "idle" /\ @]
    /\ UNCHANGED <<permits, active, handleVars, pc, shape, gone>>

\* The model is certain to end the stream: someone drains its channel, or the
\* context is done, or batchEngine.stop was called (Model.Unload calls it
\* right after shutdownFlag is set, and drainSlots then ends every stream).
\* Otherwise the last responses may wait in batchEngine.parkDelivery for a
\* reader that is gone.
Draining(r) == cancelled[r] \/ pc[r] = "stream" \/ flag

\* The forwarding goroutine: range over the model's channel ends because the
\* model closed it.
WrapperDone(r) ==
    /\ pc[r] = "stream"
    /\ ~mstream[r]
    /\ pc' = [pc EXCEPT ![r] = "rel"]
    /\ UNCHANGED <<permits, active, mActive, handleVars, shape, cancelled, gone, mstream>>

\* The forwarding goroutine: sendMessage has a message in hand, nobody reads
\* and the caller's channel is full.
WrapperBlock(r) ==
    /\ pc[r] = "stream"
    /\ gone[r]
    /\ pc' = [pc EXCEPT ![r] = "blocked"]
    /\ UNCHANGED <<permits, active, mActive, handleVars, shape, cancelled, gone, mstream>>

\* The forwarding goroutine: sendMessage returns ctx.Err().  The loop ends
\* without draining the model's channel, so the model's stream can still be
\* running.
WrapperCancel(r) ==
    /\ pc[r] \in {"stream", "blocked"}
    /\ cancelled[r]
    /\ pc' = [pc EXCEPT ![r] = "rel"]
    /\ UNCHANGED <<permits, active, mActive, handleVars, shape, cancelled, gone, mstream>>

\* The forwarding goroutine panics (streamProcessor code in streamingWith)
\* and its deferred function recovers.  The request context is not cancelled.
WrapperPanic(r) ==
    /\ ProcessCanPanic
    /\ pc[r] = "stream"
    /\ pc' = [pc EXCEPT ![r] = "rel"]
    /\ UNCHANGED <<permits, active, mActive, handleVars, shape, cancelled, gone, mstream>>

\* releaseAdmission: <-krn.admissionCh.
Release(r) ==
    /\ pc[r] = "rel"
    /\ permits' = permits - 1
    /\ pc' = [pc EXCEPT ![r] = "dec"]
    /\ UNCHANGED <<active, mActive, handleVars, shape, cancelled, gone, mstream>>

\* releaseAdmission: activeStreams.Add(-1).  For a stream, close(ch) follows.
CountDown(r) ==
    /\ pc[r] = "dec"
    /\ active' = active - 1
    /\ Leave(r)
    /\ UNCHANGED <<permits, mActive, handleVars, shape, mstream>>

-----------------------------------------------------------------------------
\* The environment: the request's context is cancelled or passes its deadline.
\* The model's stream reads the same context, also after the request is over.
Cancel(r) ==
    /\ pc[r] \notin {"idle", "panicked"} \/ mstream[r]
    /\ ~cancelled[r]
    /\ cancelled' = [cancelled EXCEPT ![r] = TRUE]
    /\ UNCHANGED <<permits, active, mActive, handleVars, pc, shape, gone, mstream>>

\* The environment: the consumer stops reading the stream it was given.
\* 20.5.3: "A consumer that stops reading must signal cancellation"; with
\* AbandonCancels it does.
Abandon(r) ==
    /\ pc[r] = "stream"
    /\ ~gone[r]
    /\ gone' = [gone EXCEPT ![r] = TRUE]
    /\ cancelled' = [cancelled EXCEPT ![r] = AbandonCancels \/ @]
    /\ UNCHANGED <<permits, active, mActive, handleVars, pc, shape, mstream>>

-----------------------------------------------------------------------------
\* Kronk.Unload: krn.shutdown.Lock and the shutdownFlag check.
UnloadBegin ==
    /\ upc = "idle"
    /\ expired' = FALSE
    /\ IF flag
       THEN ures' = "already" /\ UNCHANGED upc
       ELSE upc' = "wait" /\ UNCHANGED ures
    /\ UNCHANGED <<permits, active, mActive, flag, freed, pc, shape, cancelled,
                   gone, mstream>>

\* The environment: the context given to Unload is done.  Unload adds a five
\* second timeout when the caller gave no deadline.
UnloadDeadline ==
    /\ upc # "idle"
    /\ ~expired
    /\ expired' = TRUE
    /\ UNCHANGED <<permits, active, mActive, flag, freed, upc, ures, pc, shape,
                   cancelled, gone, mstream>>

\* Kronk.Unload: the loop sees activeStreams.Load() = 0, sets shutdownFlag and
\* unlocks.  The loop does not look at the context when the count is zero.
\* No request can count up in between: that needs the mutex.
UnloadMark ==
    /\ upc = "wait"
    /\ active = 0
    /\ flag' = TRUE
    /\ upc' = "model"
    /\ UNCHANGED <<permits, active, mActive, freed, expired, ures, pc, shape,
                   cancelled, gone, mstream>>

\* Kronk.Unload: <-ctx.Done() while streams are active.
UnloadBusy ==
    /\ upc = "wait"
    /\ active > 0
    /\ expired
    /\ upc' = "idle"
    /\ ures' = "busy"
    /\ UNCHANGED <<permits, active, mActive, flag, freed, expired, pc, shape,
                   cancelled, gone, mstream>>

\* Model.Unload: batchEngine.stop returned, the loop over Model.activeStreams
\* saw zero, and the native context was freed.
UnloadFree ==
    /\ upc = "model"
    /\ mActive = 0
    /\ freed' = TRUE
    /\ upc' = "idle"
    /\ ures' = "ok"
    /\ UNCHANGED <<permits, active, mActive, flag, expired, pc, shape, cancelled,
                   gone, mstream>>

\* Model.Unload: <-ctx.Done() in batchEngine.stop (which waits for the batch
\* loop to exit even when it is idle) or in the loop over
\* Model.activeStreams.  Model.unloaded goes back to false, but
\* Kronk.shutdownFlag stays true.
UnloadModelTimeout ==
    /\ upc = "model"
    /\ expired
    /\ upc' = "idle"
    /\ ures' = "model"
    /\ UNCHANGED <<permits, active, mActive, flag, freed, expired, pc, shape,
                   cancelled, gone, mstream>>

-----------------------------------------------------------------------------
\* Steps of a request that are certain to be taken once they can be.
RequestStep(r) ==
    \/ Enter(r) \/ Admit(r) \/ WaitCancel(r) \/ WaitTimeout(r)
    \/ SyncReturn(r) \/ StreamStart(r)
    \/ WrapperDone(r) \/ WrapperCancel(r)
    \/ Release(r) \/ CountDown(r)

UnloadStep == UnloadMark \/ UnloadBusy \/ UnloadFree \/ UnloadModelTimeout

Next ==
    \/ \E r \in Requests :
          \/ \E s \in {"sync", "stream"} : Call(r, s)
          \/ RequestStep(r)
          \/ ModelFinish(r)
          \/ WrapperBlock(r) \/ WrapperPanic(r)
          \/ Cancel(r) \/ Abandon(r)
    \/ UnloadBegin
    \/ UnloadDeadline
    \/ UnloadStep

\* Code that has started keeps running, and timers that are armed fire.  New
\* requests, cancellation, a consumer that stops reading and the start of
\* Unload are up to the environment and may never happen.
Fairness ==
    /\ \A r \in Requests : WF_vars(RequestStep(r))
    \* sync.Mutex does not starve a waiter: a request waiting for the lock
    \* gets it between two Unload calls.
    /\ \A r \in Requests : SF_vars(Enter(r))
    /\ \A r \in Requests : WF_vars(Draining(r) /\ ModelFinish(r))
    /\ WF_vars(UnloadStep)
    /\ WF_vars(UnloadDeadline)

Spec == Init /\ [][Next]_vars /\ Fairness

-----------------------------------------------------------------------------
(* Safety.  Each of these must hold in every reachable state. *)

\* Admission never lets in more operations than the handle's capacity.
CapacityRespected == Cardinality(Holders) <= Capacity

\* 20.5.3: "A permit lasts through the return of a synchronous operation or
\* terminal cleanup of a stream.  Returning a stream to the caller does not
\* release capacity."  And: "Release each owned permit ... exactly once,
\* including early errors."  The permits taken are exactly those of the
\* requests that own one; a permit that nobody will give back, or one given
\* back twice, makes the two differ.  (Needs StartCanPanic = FALSE, and so do
\* CounterMatchesCounted and QuiescentClean.)
PermitsMatchHolders == permits = Cardinality(Holders)

\* 20.5.3: "Track active use across the operation" and "Release each owned
\* ... counter ... exactly once".
CounterMatchesCounted == active = Cardinality(Counted)

\* Model.activeStreams counts exactly the streams the model is running.
ModelCounterMatches == mActive = Cardinality({r \in Requests : mstream[r]})

\* 20.5.3: "Release each owned permit, counter ... exactly once, including
\* early errors."  When every request has returned to its caller, by any
\* path, nothing is held.
QuiescentClean ==
    (\A r \in Requests : pc[r] \in {"idle", "enter", "panicked"})
    => permits = 0 /\ active = 0

\* 20.5.3: "Coordinate unload with admission and outstanding work."  Once the
\* handle is marked unloaded, no request is counted, waiting or admitted.
NoRequestAfterMarked == flag => Counted = {} /\ permits = 0

\* 20.5.3: "eviction cannot destroy a context that is still in use."
NoUseAfterFree == freed => \A r \in Requests : ~NativeWork(r)

\* While its context is not cancelled, a request's native work is covered by
\* its permit.  (Needs ProcessCanPanic = FALSE.)
PermitCoversLiveWork ==
    \A r \in Requests : NativeWork(r) /\ ~cancelled[r] => r \in Holders

\* An Unload that reports success has freed the native context.
UnloadOkMeansFreed == ures = "ok" => freed

-----------------------------------------------------------------------------
(* Rules the code is known to break; AdmissionKnown.cfg lists them. *)

\* 20.5.3: "A permit lasts through ... terminal cleanup of a stream."  The
\* permit of a cancelled stream is released by the forwarding goroutine, not
\* by the model's cleanup of the stream, so native work can outlive it.
PermitCoversNativeWork == \A r \in Requests : NativeWork(r) => r \in Holders

\* No native work runs for a handle that is marked unloaded.  The second
\* wait, in Model.Unload, is what keeps NoUseAfterFree true.
NoWorkAfterMarked == flag => \A r \in Requests : ~NativeWork(r)

\* A handle that is marked unloaded has been freed or is being freed.
MarkedMeansFreed == flag => freed \/ upc = "model"

\* 20.5.3: "Propagate cancellation into waits".  A request whose context is
\* done is not held up by Unload's wait.
EntryHonoursCancel ==
    \A r \in Requests : ~(pc[r] = "enter" /\ cancelled[r] /\ upc = "wait")

-----------------------------------------------------------------------------
(* Liveness.  Checked under Fairness. *)

\* A request waiting for the lock or for a permit is admitted, refused,
\* cancelled or timed out.
EntryEnds == \A r \in Requests : pc[r] = "enter" ~> pc[r] # "enter"
WaitEnds == \A r \in Requests : pc[r] = "wait" ~> pc[r] # "wait"

\* 20.5.3: "A consumer that stops reading must signal cancellation so a
\* blocked send cannot strand the operation."  Needs AbandonCancels = TRUE:
\* without the signal the forwarding goroutine keeps its permit until the
\* context ends for another reason.
AbandonedStreamEnds == \A r \in Requests : gone[r] ~> pc[r] = "idle"

\* Every request ends, and so does every stream the model runs.
\* (Need AbandonCancels = TRUE and both panic constants FALSE.)
RequestEnds == \A r \in Requests : pc[r] # "idle" ~> pc[r] = "idle"
ModelStreamEnds == \A r \in Requests : mstream[r] ~> ~mstream[r]

\* Unload returns, with success or an error.
UnloadEnds == upc # "idle" ~> upc = "idle"
=============================================================================
