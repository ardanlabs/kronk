------------------------------- MODULE Malina -------------------------------
(***************************************************************************)
(* A model of one Malina (stable-diffusion) handle: admission of           *)
(* generations, the hand-off of a request to one of the worker goroutines, *)
(* cancellation, a native failure that poisons the handle, and Unload.     *)
(* The code is sdk/malina/malina.go (submit, request.cancel, worker,       *)
(* start, poison, Unload, unloadBackend) and, in                           *)
(* sdk/malina/model/model.go, what Generate, Stop and Unload of one native *)
(* context promise to the worker (runGeneration, withGeneration).  Manual  *)
(* section 20.8.2 states the rules; the invariants at the end of this file *)
(* are those rules.                                                        *)
(*                                                                         *)
(* Each action is one step that the Go code performs without another       *)
(* goroutine being able to observe a half-way state (one mutex section,    *)
(* one atomic operation, one channel operation).  The comment on each      *)
(* action names the Go code it stands for.  When that code changes,        *)
(* change the action with it.                                              *)
(*                                                                         *)
(* How this differs from Bucky.tla and .tla/admission: the native contexts *)
(* belong to worker goroutines, not to callers, so a caller hands its      *)
(* request over and waits; the count of active calls is advisory (Unload   *)
(* does not wait for it: it cancels running work and waits for the         *)
(* workers); and an Unload whose context ends leaves the cleanup running.  *)
(*                                                                         *)
(* Left out on purpose: images, progress events and what a generation      *)
(* computes; wall-clock time (a timeout is an action that may happen at    *)
(* any moment it is armed); Init (one mutex section, the same shape as     *)
(* bucky.Init in Bucky.tla); the failure path of NewWithContext (one       *)
(* goroutine); the process-wide nativeGate, which makes the release of a   *)
(* context wait for every running generation of every handle; and the      *)
(* pool engine, which is the subject of .tla/pool: of it only the read of  *)
(* ActiveStreams before Unload is here.  A request identity is reused only *)
(* after the worker that took its previous use has let go of it.           *)
(*                                                                         *)
(* Run:  the command is at the top of Malina.cfg and MalinaLive.cfg        *)
(***************************************************************************)
EXTENDS Integers, FiniteSets

CONSTANTS
    Requests,     \* concurrent callers of one handle
    Workers,      \* the worker goroutines, one native context each; Config.Concurrency
    NoRequest,    \* not a request
    QueueDepth,   \* Config.QueueDepth
    ResetCanFail  \* TRUE: sd.CancelGeneration can return an error

ASSUME /\ QueueDepth \in Nat
       /\ Workers # {}
       /\ NoRequest \notin Requests
       /\ ResetCanFail \in BOOLEAN

\* cap(m.admit) in NewWithContext.
Capacity == Cardinality(Workers) + QueueDepth

VARIABLES
    closed,     \* Malina.closed; m.stop is closed in the same mutex section
    poisoned,   \* Malina.terminal is ErrPoisoned
    admit,      \* len(m.admit)
    active,     \* Malina.active
    pc,         \* pc[r]: where request r is
    cancelled,  \* cancelled[r]: the request's context is done
    rstart,     \* request.start
    rstop,      \* request.stop
    slot,       \* the request's done channel (capacity one): "empty" or "full"
    wpc,        \* wpc[w]: where worker w is
    wreq,       \* wreq[w]: the request worker w took from m.jobs
    bstop,      \* bstop[w]: Model.Stop was called on the worker's context
    dirty,      \* dirty[w]: a cancelled run left the context without its reset
    unloaded,   \* unloaded[w]: the worker's native context is freed
    doneClosed, \* m.done is closed
    upc,        \* where Unload is
    uexp,       \* the context given to Unload is done
    ures,       \* what the last Unload returned
    sawIdle,    \* the pool read ActiveStreams() = 0 and has not called Unload yet
    \* What has gone wrong so far; the rules below say these stay FALSE.
    struck,     \* an Unload that followed an idle read ended admitted work
    resent      \* a second result was sent to one request

vars == <<closed, poisoned, admit, active, pc, cancelled, rstart, rstop, slot,
          wpc, wreq, bstop, dirty, unloaded, doneClosed, upc, uexp,
          ures, sawIdle, struck, resent>>

\* Requests that own an admission permit.
Holders == {r \in Requests : pc[r] \in {"count", "send", "wait", "block", "dec", "rel"}}

\* Requests between m.active.Add(1) and m.active.Add(-1).
Counted == {r \in Requests : pc[r] \in {"send", "wait", "block", "dec"}}

\* Workers whose native context may be executing.
Running == {w \in Workers : wpc[w] = "run"}

\* Workers that have a request in hand and owe it a result.
Serving == {w \in Workers : wpc[w] \in {"run", "post", "psend", "send"}}

TypeOK ==
    /\ closed \in BOOLEAN
    /\ poisoned \in BOOLEAN
    /\ admit \in 0..Capacity
    /\ active \in 0..Cardinality(Requests)
    /\ pc \in [Requests -> {"idle", "check", "admit", "count", "send", "wait",
                            "block", "dec", "rel"}]
    /\ cancelled \in [Requests -> BOOLEAN]
    /\ rstart \in [Requests -> BOOLEAN]
    /\ rstop \in [Requests -> BOOLEAN]
    /\ slot \in [Requests -> {"empty", "full"}]
    /\ wpc \in [Workers -> {"idle", "start", "run", "post", "psend", "send",
                             "unload", "exited"}]
    /\ wreq \in [Workers -> Requests \cup {NoRequest}]
    /\ bstop \in [Workers -> BOOLEAN]
    /\ dirty \in [Workers -> BOOLEAN]
    /\ unloaded \in [Workers -> BOOLEAN]
    /\ doneClosed \in BOOLEAN
    /\ upc \in {"idle", "wait"}
    /\ uexp \in BOOLEAN
    /\ ures \in {"none", "ok", "ctx"}
    /\ sawIdle \in BOOLEAN
    /\ struck \in BOOLEAN
    /\ resent \in BOOLEAN

\* NewWithContext has returned: every context is loaded and every worker is
\* at its select.
Init ==
    /\ closed = FALSE
    /\ poisoned = FALSE
    /\ admit = 0
    /\ active = 0
    /\ pc = [r \in Requests |-> "idle"]
    /\ cancelled = [r \in Requests |-> FALSE]
    /\ rstart = [r \in Requests |-> FALSE]
    /\ rstop = [r \in Requests |-> FALSE]
    /\ slot = [r \in Requests |-> "empty"]
    /\ wpc = [w \in Workers |-> "idle"]
    /\ wreq = [w \in Workers |-> NoRequest]
    /\ bstop = [w \in Workers |-> FALSE]
    /\ dirty = [w \in Workers |-> FALSE]
    /\ unloaded = [w \in Workers |-> FALSE]
    /\ doneClosed = FALSE
    /\ upc = "idle"
    /\ uexp = FALSE
    /\ ures = "none"
    /\ sawIdle = FALSE
    /\ struck = FALSE
    /\ resent = FALSE

handleVars == <<closed, poisoned, bstop, doneClosed, upc, uexp, ures, sawIdle, struck>>
workerVars == <<wpc, wreq, dirty, unloaded, resent>>
reqFlags == <<rstart, rstop, slot>>

-----------------------------------------------------------------------------
(* Requests: Generate, Detail and GenerateVideo, which all call submit. *)

\* submit returns to its caller, before it was admitted.
Return(r) ==
    /\ pc' = [pc EXCEPT ![r] = "idle"]
    /\ cancelled' = [cancelled EXCEPT ![r] = FALSE]

\* submit is about to return, after it was admitted: the deferred functions
\* are next.  Nothing looks at the request's context from here on.
Leave(r) ==
    /\ pc' = [pc EXCEPT ![r] = "dec"]
    /\ cancelled' = [cancelled EXCEPT ![r] = FALSE]

\* The request struct of r is garbage: its caller has returned and no
\* worker has it in hand.  The next call of r makes a new one: nothing
\* started, nothing stopped, no result.
Forget(r) ==
    /\ rstart' = [rstart EXCEPT ![r] = FALSE]
    /\ rstop' = [rstop EXCEPT ![r] = FALSE]
    /\ slot' = [slot EXCEPT ![r] = "empty"]

\* A caller invokes an operation and reaches closedError in submit.
Call(r) ==
    /\ pc[r] = "idle"
    /\ \A w \in Workers : wreq[w] # r
    /\ pc' = [pc EXCEPT ![r] = "check"]
    /\ UNCHANGED <<handleVars, workerVars, reqFlags, admit, active, cancelled>>

\* submit: m.closedError(), one section of m.mu.
Check(r) ==
    /\ pc[r] = "check"
    /\ IF closed
       THEN Return(r)
       ELSE pc' = [pc EXCEPT ![r] = "admit"] /\ UNCHANGED cancelled
    /\ UNCHANGED <<handleVars, workerVars, reqFlags, admit, active>>

\* submit, the first select: m.admit <- struct{}{}.
Admit(r) ==
    /\ pc[r] = "admit"
    /\ admit < Capacity
    /\ admit' = admit + 1
    /\ pc' = [pc EXCEPT ![r] = "count"]
    /\ UNCHANGED <<handleVars, workerVars, reqFlags, active, cancelled>>

\* submit, the first select: <-ctx.Done().
AdmitCancel(r) ==
    /\ pc[r] = "admit"
    /\ cancelled[r]
    /\ Return(r)
    /\ UNCHANGED <<handleVars, workerVars, reqFlags, admit, active>>

\* submit, the first select: <-timer.C (ErrAdmissionTimeout).
AdmitTimeout(r) ==
    /\ pc[r] = "admit"
    /\ Return(r)
    /\ UNCHANGED <<handleVars, workerVars, reqFlags, admit, active>>

\* submit, the first select: <-m.stop.
AdmitClosed(r) ==
    /\ pc[r] = "admit"
    /\ closed
    /\ Return(r)
    /\ UNCHANGED <<handleVars, workerVars, reqFlags, admit, active>>

\* submit: m.active.Add(1).
Count(r) ==
    /\ pc[r] = "count"
    /\ active' = active + 1
    /\ pc' = [pc EXCEPT ![r] = "send"]
    /\ UNCHANGED <<handleVars, workerVars, reqFlags, admit, cancelled>>

\* submit, the second select: m.jobs <- &r, which is also the receive in
\* worker.  The channel has no buffer: the request goes to a worker that is
\* at its select.  The admission timeout no longer applies.
Handoff(r, w) ==
    /\ pc[r] = "send"
    /\ wpc[w] = "idle"
    /\ pc' = [pc EXCEPT ![r] = "wait"]
    /\ wpc' = [wpc EXCEPT ![w] = "start"]
    /\ wreq' = [wreq EXCEPT ![w] = r]
    /\ UNCHANGED <<handleVars, dirty, unloaded, resent, reqFlags, admit,
                   active, cancelled>>

\* submit, the second select: <-ctx.Done() or <-m.stop.  The deferred
\* m.active.Add(-1) is next.
SendGiveUp(r) ==
    /\ pc[r] = "send"
    /\ cancelled[r] \/ closed
    /\ Leave(r)
    /\ UNCHANGED <<handleVars, workerVars, reqFlags, admit, active>>

\* submit, the third select, or the plain receive after cancel returned
\* false: out := <-r.done.
TakeResult(r) ==
    /\ pc[r] \in {"wait", "block"}
    /\ slot[r] # "empty"
    /\ slot' = [slot EXCEPT ![r] = "empty"]
    /\ Leave(r)
    /\ UNCHANGED <<handleVars, workerVars, rstart, rstop, admit, active>>

\* submit, the third select: <-ctx.Done() or <-m.stop, then r.cancel(), one
\* section of r.mu.  If the worker has started the request the caller must
\* wait for the result; otherwise the request is marked stopped and the
\* caller leaves.
WaitGiveUp(r) ==
    /\ pc[r] = "wait"
    /\ cancelled[r] \/ closed
    /\ IF rstart[r]
       THEN /\ pc' = [pc EXCEPT ![r] = "block"]
            /\ UNCHANGED <<rstop, cancelled>>
       ELSE /\ rstop' = [rstop EXCEPT ![r] = TRUE]
            /\ Leave(r)
    /\ UNCHANGED <<handleVars, workerVars, rstart, slot, admit, active>>

\* submit returns: the deferred m.active.Add(-1).
CountDown(r) ==
    /\ pc[r] = "dec"
    /\ active' = active - 1
    /\ pc' = [pc EXCEPT ![r] = "rel"]
    /\ UNCHANGED <<handleVars, workerVars, reqFlags, admit, cancelled>>

\* submit returns: the deferred <-m.admit.
Release(r) ==
    /\ pc[r] = "rel"
    /\ admit' = admit - 1
    /\ pc' = [pc EXCEPT ![r] = "idle"]
    /\ IF \E w \in Workers : wreq[w] = r THEN UNCHANGED reqFlags ELSE Forget(r)
    /\ UNCHANGED <<handleVars, workerVars, active, cancelled>>

\* The environment: the request's context is cancelled or passes its deadline.
Cancel(r) ==
    /\ pc[r] \in {"check", "admit", "count", "send", "wait", "block"}
    /\ ~cancelled[r]
    /\ cancelled' = [cancelled EXCEPT ![r] = TRUE]
    /\ UNCHANGED <<handleVars, workerVars, reqFlags, admit, active, pc>>

-----------------------------------------------------------------------------
(* Workers: Malina.worker, one goroutine for each native context. *)

\* A result goes into the request's done channel and the worker lets go of
\* the request.  The channel has room for one and the worker never waits
\* for a reader; if the caller has returned already, nobody will read it.
SendResult(r) ==
    /\ resent' = (resent \/ slot[r] # "empty")
    /\ IF pc[r] = "idle"
       THEN Forget(r)
       ELSE slot' = [slot EXCEPT ![r] = "full"] /\ UNCHANGED <<rstart, rstop>>

\* worker, the select: <-m.stop.  The worker returns; unloadBackend is next.
WStop(w) ==
    /\ wpc[w] = "idle"
    /\ closed
    /\ wpc' = [wpc EXCEPT ![w] = "unload"]
    /\ UNCHANGED <<handleVars, wreq, dirty, unloaded, resent, reqFlags,
                   admit, active, pc, cancelled>>

\* worker: m.start(r), one section of m.mu and r.mu, and for a request that
\* does not start the send of the error on r.done.  A request is refused
\* when the handle is closed, when its caller has marked it stopped, or
\* when its context is done (start then marks it stopped itself, which
\* nobody reads afterwards); otherwise it is marked started.
WStart(w) ==
    /\ wpc[w] = "start"
    /\ LET r == wreq[w] IN
          IF closed \/ rstop[r] \/ cancelled[r]
          THEN /\ SendResult(r)
               /\ wpc' = [wpc EXCEPT ![w] = "idle"]
               /\ wreq' = [wreq EXCEPT ![w] = NoRequest]
          ELSE /\ rstart' = [rstart EXCEPT ![r] = TRUE]
               /\ wpc' = [wpc EXCEPT ![w] = "run"]
               /\ UNCHANGED <<rstop, slot, resent, wreq>>
    /\ UNCHANGED <<handleVars, dirty, unloaded, admit, active, pc,
                   cancelled>>

\* worker: r.run(b) returns, which is Model.Generate, Detail or
\* GenerateVideo on the worker's context.
\*   "ok"      the generation finished.
\*   "ctx"     the request's context is done: runGeneration asked the native
\*             code to cancel, waited for it to return, and reset the
\*             context (sd.CancelReset).
\*   "closed"  the same, because Model.Stop was called.
\*   "native"  the native code failed (ErrNativeGeneration).
\* When the cancel or the reset returns an error, runGeneration still
\* returns the context's error, not ErrNativeGeneration.
WRunEnd(w) ==
    /\ wpc[w] = "run"
    /\ \E out \in {"ok", "ctx", "closed", "native"} :
          /\ out = "ctx" => cancelled[wreq[w]]
          /\ out = "closed" => bstop[w]
          /\ wpc' = [wpc EXCEPT ![w] = IF out = "native" THEN "post" ELSE "send"]
          /\ IF out \in {"ctx", "closed"} /\ ResetCanFail
             THEN \E d \in BOOLEAN : dirty' = [dirty EXCEPT ![w] = @ \/ d]
             ELSE UNCHANGED dirty
    /\ UNCHANGED <<handleVars, wreq, unloaded, resent, reqFlags, admit, active,
                   pc, cancelled>>

\* worker: m.poison(), one section of m.mu: the handle becomes terminal and,
\* unless it is closed already, every context is told to stop and m.stop is
\* closed.
WPoison(w) ==
    /\ wpc[w] = "post"
    /\ poisoned' = TRUE
    /\ closed' = TRUE
    /\ bstop' = IF closed THEN bstop ELSE [v \in Workers |-> TRUE]
    /\ wpc' = [wpc EXCEPT ![w] = "psend"]
    /\ UNCHANGED <<doneClosed, upc, uexp, ures, sawIdle, struck, wreq,
                   dirty, unloaded, resent, reqFlags, admit, active, pc,
                   cancelled>>

\* worker: r.done <- result.  After a native failure the worker returns and
\* unloadBackend is next; otherwise it goes back to its select.
WSend(w) ==
    /\ wpc[w] \in {"send", "psend"}
    /\ SendResult(wreq[w])
    /\ wpc' = [wpc EXCEPT ![w] = IF wpc[w] = "psend" THEN "unload" ELSE "idle"]
    /\ wreq' = [wreq EXCEPT ![w] = NoRequest]
    /\ UNCHANGED <<handleVars, dirty, unloaded, admit, active, pc, cancelled>>

\* worker returns: unloadBackend, which is Model.Unload (Stop, then
\* sd.FreeContext under the context's mutex), and workers.Done.
WUnload(w) ==
    /\ wpc[w] = "unload"
    /\ unloaded' = [unloaded EXCEPT ![w] = TRUE]
    /\ bstop' = [bstop EXCEPT ![w] = TRUE]
    /\ wpc' = [wpc EXCEPT ![w] = "exited"]
    /\ UNCHANGED <<closed, poisoned, doneClosed, upc, uexp, ures, sawIdle,
                   struck, wreq, dirty, resent, reqFlags, admit, active,
                   pc, cancelled>>

\* The goroutine started by NewWithContext: m.workers.Wait() returns and
\* close(m.done).
DoneClose ==
    /\ ~doneClosed
    /\ \A w \in Workers : wpc[w] = "exited"
    /\ doneClosed' = TRUE
    /\ UNCHANGED <<closed, poisoned, bstop, upc, uexp, ures, sawIdle, struck,
                   workerVars, reqFlags, admit, active, pc, cancelled>>

-----------------------------------------------------------------------------
(* Unload. *)

\* The pool engine, before it unloads a handle: ActiveStreams() = 0, which
\* is m.active.Load() (eviction in sdk/pool/engine/eviction.go).
EvictRead ==
    /\ upc = "idle"
    /\ ~sawIdle
    /\ active = 0
    /\ sawIdle' = TRUE
    /\ UNCHANGED <<closed, poisoned, bstop, doneClosed, upc, uexp, ures, struck,
                   workerVars, reqFlags, admit, active, pc, cancelled>>

\* Malina.Unload, the section of m.mu: unless the handle is closed already,
\* mark it closed, call Stop on every context and close m.stop.  Unload does
\* not look at m.active.
UnloadCall ==
    /\ upc = "idle"
    /\ closed' = TRUE
    /\ bstop' = IF closed THEN bstop ELSE [v \in Workers |-> TRUE]
    /\ struck' = (struck \/ (~closed /\ sawIdle /\ active > 0))
    /\ sawIdle' = FALSE
    /\ upc' = "wait"
    /\ uexp' = FALSE
    /\ UNCHANGED <<poisoned, doneClosed, ures, workerVars, reqFlags, admit,
                   active, pc, cancelled>>

\* The environment: the context given to Unload is done.
UnloadDeadline ==
    /\ upc = "wait"
    /\ ~uexp
    /\ uexp' = TRUE
    /\ UNCHANGED <<closed, poisoned, bstop, doneClosed, upc, ures, sawIdle,
                   struck, workerVars, reqFlags, admit, active, pc, cancelled>>

\* Malina.Unload, the select: <-m.done.
UnloadDone ==
    /\ upc = "wait"
    /\ doneClosed
    /\ upc' = "idle"
    /\ ures' = "ok"
    /\ UNCHANGED <<closed, poisoned, bstop, doneClosed, uexp, sawIdle, struck,
                   workerVars, reqFlags, admit, active, pc, cancelled>>

\* Malina.Unload, the select: <-ctx.Done().  The workers go on.
UnloadTimeout ==
    /\ upc = "wait"
    /\ uexp
    /\ upc' = "idle"
    /\ ures' = "ctx"
    /\ UNCHANGED <<closed, poisoned, bstop, doneClosed, uexp, sawIdle, struck,
                   workerVars, reqFlags, admit, active, pc, cancelled>>

-----------------------------------------------------------------------------
\* Steps of a request that are certain to be taken once they can be.
RequestStep(r) ==
    \/ Check(r) \/ Admit(r) \/ AdmitCancel(r) \/ AdmitTimeout(r) \/ AdmitClosed(r)
    \/ Count(r) \/ SendGiveUp(r) \/ TakeResult(r) \/ WaitGiveUp(r)
    \/ CountDown(r) \/ Release(r)

WorkerStep(w) == WStop(w) \/ WStart(w) \/ WRunEnd(w) \/ WPoison(w) \/ WSend(w) \/ WUnload(w)

Next ==
    \/ \E r \in Requests :
          \/ Call(r) \/ RequestStep(r) \/ Cancel(r)
          \/ \E w \in Workers : Handoff(r, w)
    \/ \E w \in Workers : WorkerStep(w)
    \/ DoneClose
    \/ EvictRead \/ UnloadCall \/ UnloadDeadline \/ UnloadDone \/ UnloadTimeout

\* Code that has started keeps running, timers that are armed fire, and a
\* native generation returns (sooner once it is asked to cancel).  New
\* calls, cancellation and the call of Unload are up to the environment and
\* may never happen.
Fairness ==
    /\ \A r \in Requests : WF_vars(RequestStep(r))
    \* A channel serves its blocked senders in the order they arrived: a
    \* request waiting for a worker is not passed over for ever.
    /\ \A r \in Requests : SF_vars(\E w \in Workers : Handoff(r, w))
    /\ \A w \in Workers : WF_vars(WorkerStep(w))
    /\ WF_vars(DoneClose)
    /\ WF_vars(UnloadDone \/ UnloadTimeout)
    /\ WF_vars(UnloadDeadline)

Spec == Init /\ [][Next]_vars /\ Fairness

-----------------------------------------------------------------------------
(* Safety.  Each of these must hold in every reachable state. *)

\* Admission never lets in more calls than Concurrency + QueueDepth, and
\* the permits and the count are given back on every path.
CapacityRespected == Cardinality(Holders) <= Capacity
PermitsMatchHolders == admit = Cardinality(Holders)
CounterMatchesCounted == active = Cardinality(Counted)
QuiescentClean ==
    (\A r \in Requests : pc[r] \in {"idle", "check", "admit"}) => admit = 0 /\ active = 0

\* 20.8.2: "Each reusable native context executes one generation at a
\* time."  A request is in the hands of one worker at most.
OneWorkerPerRequest ==
    \A w1, w2 \in Workers : w1 # w2 /\ wreq[w1] # NoRequest => wreq[w1] # wreq[w2]

\* 20.8.2: "A cancelled waiter must not consume a worker."  A context runs
\* only a request that was marked started and was never marked stopped.
CancelledWaiterNotRun ==
    \A w \in Serving : rstart[wreq[w]] /\ ~rstop[wreq[w]]

\* 20.8.2: "For running work, request cancellation, wait for native
\* execution to stop".  While a worker has a started request in hand, the
\* caller of that request has not returned.
CallerWaitsForNative ==
    \A w \in Serving : pc[wreq[w]] \in {"wait", "block"}

\* 20.8.2: "Keep per-request progress and final results associated with the
\* correct caller."  A request gets one result, and a caller that was told
\* to wait for a started request gets the result of that run.
OneResultPerRequest == ~resent
StartedMeansServed ==
    \A r \in Requests :
        pc[r] = "block" => slot[r] # "empty" \/ \E w \in Serving : wreq[w] = r

\* 20.8.2: "ensure the context is safe before reuse.  A failed reset must
\* not hand a damaged context to another request."  (Needs ResetCanFail =
\* FALSE.)
DirtyNeverReused == \A w \in Running : ~dirty[w]

\* Closing the handle, by Unload or by a native failure, asks every context
\* to stop; a poisoned handle is closed.
ClosedMeansStopped == closed => \A w \in Workers : bstop[w]
PoisonedMeansClosed == poisoned => closed

\* A context is freed by its own worker, after its last run, and m.done is
\* closed only when every context is freed.
NoUseAfterUnload == \A w \in Workers : unloaded[w] => wpc[w] = "exited"
DoneMeansUnloaded == doneClosed => \A w \in Workers : unloaded[w]

\* 20.8.2: "If an unload caller times out, cleanup can continue and a later
\* call can wait for it."  Only an Unload that saw m.done closed reports
\* success.
UnloadOkMeansFreed == ures = "ok" => doneClosed

-----------------------------------------------------------------------------
(* Rules the code is known to break; MalinaKnown.cfg lists them. *)

\* 20.5.2: "Recheck active use before unloading, including on explicit
\* invalidation."  eviction.go: "Unload performs the authoritative final
\* check for the smaller race between this read and its shutdown lock."  An
\* Unload that the pool calls after it read ActiveStreams() = 0 does not end
\* a generation that was admitted in between.
EvictionSparesActiveWork == ~struck

-----------------------------------------------------------------------------
(* Liveness.  Checked under Fairness. *)

\* Every call returns: with an image, or with an error that says why.
RequestEnds == \A r \in Requests : pc[r] # "idle" ~> pc[r] = "idle"

\* 20.8.2: "Verify the next request succeeds or receives a clear
\* unavailable result."  A caller that waits for a started request gets its
\* result.
BlockedCallerServed == \A r \in Requests : pc[r] = "block" ~> pc[r] = "dec"

\* 20.8.2: "If an unload caller times out, cleanup can continue and a later
\* call can wait for it."  Once the handle is closed every context is freed,
\* whether or not an Unload is still waiting, and every Unload returns.
CleanupCompletes == closed ~> doneClosed
UnloadEnds == upc # "idle" ~> upc = "idle"
=============================================================================
