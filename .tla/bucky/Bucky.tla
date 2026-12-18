------------------------------- MODULE Bucky -------------------------------
(***************************************************************************)
(* A model of one Bucky (whisper) handle: library initialization, New,     *)
(* admission of transcriptions and streams, the pool of whisper states,    *)
(* and Unload.  The code is sdk/bucky/init.go, bucky.go, acquire.go,       *)
(* transcribe.go and stream.go, plus sdk/bucky/model/model.go (Unload),    *)
(* pool.go (statePool) and the parts of transcribe.go and stream.go that   *)
(* take and return a state.  Manual section 20.8.2 states the rules; the   *)
(* invariants at the end of this file are those rules.                     *)
(*                                                                         *)
(* Each action is one step that the Go code performs without another       *)
(* goroutine being able to observe a half-way state (one mutex section,    *)
(* one atomic operation, one channel operation).  The comment on each      *)
(* action names the Go code it stands for.  When that code changes,        *)
(* change the action with it.                                              *)
(*                                                                         *)
(* Two shapes of request are modelled:                                     *)
(*   "sync"    Transcribe and TranscribeFile.  The permit is released by   *)
(*             a defer when the call returns.                              *)
(*   "multi"   TranscribeChannels and TranscribeChannelsFile with two      *)
(*             channels: the call takes and returns a state once per       *)
(*             channel under one permit.  After the first channel it goes  *)
(*             on as "sync".                                               *)
(*   "stream"  NewStream.  The stream keeps its permit, its count and its  *)
(*             state until its worker goroutine exits.  What happens       *)
(*             inside a stream (Feed, Reset, Events, Close) is the         *)
(*             subject of BuckyStream.tla; here a stream is open, or its   *)
(*             worker is blocked sending a terminal error, or it is        *)
(*             releasing.                                                  *)
(*                                                                         *)
(* How this differs from .tla/admission (the llama handle), which has the  *)
(* same admission permit, active count and Unload: Bucky has a second      *)
(* resource under the permit (the state), a stream has no context of its   *)
(* own (only Close ends it), the permit is released by the worker itself   *)
(* after its last native call, and Model.Unload has no wait of its own.    *)
(* Three rules that the llama handle breaks hold here for that reason:     *)
(* PermitCoversNativeWork, NoWorkAfterMarked and MarkedMeansFreed.         *)
(*                                                                         *)
(* Left out on purpose: audio, text and what a decode computes; wall-clock *)
(* time (a timeout is an action that may happen at any moment it is        *)
(* armed); Init called again after it has succeeded (it takes the mutex    *)
(* and returns nil); errors before the state is taken (they follow the     *)
(* path of a cancelled wait for a state); panics in native code on the     *)
(* worker goroutine (nothing recovers them: the process ends); callers     *)
(* that use sdk/bucky/model.Model directly, without the Bucky wrapper      *)
(* (Model.Unload does not wait for them); and the pool engine, which is    *)
(* the subject of .tla/pool.  A request identity is reused only after its  *)
(* previous use has released everything.                                   *)
(*                                                                         *)
(* Run:  the command is at the top of Bucky.cfg and BuckyLive.cfg          *)
(***************************************************************************)
EXTENDS Integers, FiniteSets

CONSTANTS
    Inits,          \* concurrent callers of bucky.Init
    Requests,       \* concurrent callers of one handle
    States,         \* the whisper states of the handle; Config.NSeqMax of them
    NoState,        \* not a state
    QueueDepth,     \* Config.QueueDepth
    StartCanPanic,  \* TRUE: Model.NewStream may panic on the caller's goroutine
    OwnersClose     \* TRUE: whoever opened a stream is certain to call Close

ASSUME /\ QueueDepth \in Nat
       /\ States # {}
       /\ NoState \notin States
       /\ StartCanPanic \in BOOLEAN
       /\ OwnersClose \in BOOLEAN

\* cap(b.admissionCh) in NewWithContext.
Capacity == Cardinality(States) + QueueDepth

VARIABLES
    initLock,   \* initMu is held by an Init
    ipc,        \* ipc[i]: where Init caller i is
    libLoaded,  \* whisper.Load has succeeded (backend.NativeInit.WhisperLoaded)
    initDone,   \* initDone
    npc,        \* where the caller of New is
    nres,       \* what the last New returned
    hstate,     \* "none": no handle; "ready": New returned it; "freed": Model.Unload ran
    permits,    \* len(b.admissionCh)
    active,     \* Bucky.activeStreams
    avail,      \* the states in statePool.avail
    flag,       \* Bucky.shutdownFlag
    upc,        \* where Unload is
    expired,    \* the context given to Unload is done
    ures,       \* what the last Unload returned
    pc,         \* pc[r]: where request r is
    shape,      \* shape[r]: "sync", "multi" or "stream"
    st,         \* st[r]: the state request r holds, or NoState
    cancelled,  \* cancelled[r]: the request's context is done
    gone,       \* gone[r]: the consumer has stopped reading the stream's events
    closed      \* closed[r]: Stream.Close has been called (closeC is closed)

vars == <<initLock, ipc, libLoaded, initDone, npc, nres, hstate, permits,
          active, avail, flag, upc, expired, ures, pc, shape, st, cancelled,
          gone, closed>>

libVars == <<initLock, ipc, libLoaded, initDone, npc, nres>>
handleVars == <<hstate, flag, upc, expired, ures>>

\* Requests that own a permit: admitted, and not yet at the receive in
\* releaseModel.  An open stream is among them.
Holders == {r \in Requests :
               pc[r] \in {"state", "run", "start", "open", "stuck", "relS", "rel"}}

\* Requests between activeStreams.Add(1) and activeStreams.Add(-1).
Counted == Holders \cup {r \in Requests : pc[r] \in {"wait", "dec"}}

\* Requests that own a state.
Owners == {r \in Requests : st[r] # NoState}

\* Requests for which a native call on the whisper context and on the
\* request's state may be running: whisper.FullWithState in Model.Transcribe,
\* or the decode closure of a stream's worker.
NativeWork(r) == pc[r] \in {"run", "open"}

TypeOK ==
    /\ initLock \in BOOLEAN
    /\ ipc \in [Inits -> {"idle", "in", "loaded"}]
    /\ libLoaded \in BOOLEAN
    /\ initDone \in BOOLEAN
    /\ npc \in {"idle", "check", "load"}
    /\ nres \in {"none", "ok", "notinit", "error"}
    /\ hstate \in {"none", "ready", "freed"}
    /\ permits \in 0..Capacity
    /\ active \in 0..Cardinality(Requests)
    /\ avail \subseteq States
    /\ flag \in BOOLEAN
    /\ upc \in {"idle", "wait", "model"}
    /\ expired \in BOOLEAN
    /\ ures \in {"none", "ok", "already", "busy"}
    /\ pc \in [Requests -> {"idle", "enter", "wait", "state", "run", "start",
                            "open", "stuck", "relS", "rel", "dec", "panicked"}]
    /\ shape \in [Requests -> {"sync", "multi", "stream"}]
    /\ st \in [Requests -> States \cup {NoState}]
    /\ cancelled \in [Requests -> BOOLEAN]
    /\ gone \in [Requests -> BOOLEAN]
    /\ closed \in [Requests -> BOOLEAN]

Init ==
    /\ initLock = FALSE
    /\ ipc = [i \in Inits |-> "idle"]
    /\ libLoaded = FALSE
    /\ initDone = FALSE
    /\ npc = "idle"
    /\ nres = "none"
    /\ hstate = "none"
    /\ permits = 0
    /\ active = 0
    /\ avail = {}
    /\ flag = FALSE
    /\ upc = "idle"
    /\ expired = FALSE
    /\ ures = "none"
    /\ pc = [r \in Requests |-> "idle"]
    /\ shape = [r \in Requests |-> "sync"]
    /\ st = [r \in Requests |-> NoState]
    /\ cancelled = [r \in Requests |-> FALSE]
    /\ gone = [r \in Requests |-> FALSE]
    /\ closed = [r \in Requests |-> FALSE]

reqVars == <<permits, active, avail, pc, shape, st, cancelled, gone, closed>>

-----------------------------------------------------------------------------
(* The library: bucky.Init and bucky.New. *)

\* Init: initMu.Lock, and initDone is false.  (With initDone true Init
\* returns nil at once.)
InitBegin(i) ==
    /\ ipc[i] = "idle"
    /\ ~initLock
    /\ ~initDone
    /\ initLock' = TRUE
    /\ ipc' = [ipc EXCEPT ![i] = "in"]
    /\ UNCHANGED <<libLoaded, initDone, npc, nres, handleVars, reqVars>>

\* Init: backend.Register and whisper.Load.  On an error Init returns and
\* the deferred Unlock runs.
InitLoad(i) ==
    /\ ipc[i] = "in"
    /\ \/ /\ libLoaded' = TRUE
          /\ ipc' = [ipc EXCEPT ![i] = "loaded"]
          /\ UNCHANGED initLock
       \/ /\ ipc' = [ipc EXCEPT ![i] = "idle"]
          /\ initLock' = FALSE
          /\ UNCHANGED libLoaded
    /\ UNCHANGED <<initDone, npc, nres, handleVars, reqVars>>

\* Init: the device-registry query, whisper.Init and whisper.LogSet, then
\* initDone = true; or one of them fails.  The library stays loaded either
\* way.  The deferred Unlock runs.
InitFinish(i) ==
    /\ ipc[i] = "loaded"
    /\ initDone' \in BOOLEAN
    /\ ipc' = [ipc EXCEPT ![i] = "idle"]
    /\ initLock' = FALSE
    /\ UNCHANGED <<libLoaded, npc, nres, handleVars, reqVars>>

\* A caller invokes New / NewWithContext and reaches initMu.Lock in
\* Initialized.  One handle is modelled, so New is called while there is
\* none.
NewCall ==
    /\ npc = "idle"
    /\ hstate = "none"
    /\ npc' = "check"
    /\ UNCHANGED <<initLock, ipc, libLoaded, initDone, nres, handleVars, reqVars>>

\* NewWithContext: Initialized(), which takes initMu.  A running Init holds
\* it, so New waits for that Init's outcome.
NewCheck ==
    /\ npc = "check"
    /\ ~initLock
    /\ IF initDone
       THEN npc' = "load" /\ UNCHANGED nres
       ELSE npc' = "idle" /\ nres' = "notinit"
    /\ UNCHANGED <<initLock, ipc, libLoaded, initDone, handleVars, reqVars>>

\* NewWithContext: model.NewModel (whisper.InitFromFileWithParamsNoState and
\* newStatePool) returns a model or an error.  On an error it has freed what
\* it allocated.
NewLoad ==
    /\ npc = "load"
    /\ npc' = "idle"
    /\ \/ /\ hstate' = "ready"
          /\ avail' = States
          /\ nres' = "ok"
       \/ /\ nres' = "error"
          /\ UNCHANGED <<hstate, avail>>
    /\ UNCHANGED <<initLock, ipc, libLoaded, initDone, flag, upc, expired, ures,
                   permits, active, pc, shape, st, cancelled, gone, closed>>

-----------------------------------------------------------------------------
(* Requests. *)

\* Request r is over: it is idle again.
Leave(r) ==
    /\ pc' = [pc EXCEPT ![r] = "idle"]
    /\ shape' = [shape EXCEPT ![r] = "sync"]
    /\ cancelled' = [cancelled EXCEPT ![r] = FALSE]
    /\ gone' = [gone EXCEPT ![r] = FALSE]
    /\ closed' = [closed EXCEPT ![r] = FALSE]

\* A caller invokes an operation on the handle and reaches b.shutdown.Lock
\* in acquireModel.
Call(r, s) ==
    /\ pc[r] = "idle"
    /\ hstate # "none"
    /\ shape' = [shape EXCEPT ![r] = s]
    /\ pc' = [pc EXCEPT ![r] = "enter"]
    /\ UNCHANGED <<libVars, handleVars, permits, active, avail, st, cancelled,
                   gone, closed>>

\* acquireModel, the mutex section: refuse an unloaded handle, else
\* activeStreams.Add(1).  Unload holds the same mutex for its whole wait, and
\* Lock does not look at the request's context.
Enter(r) ==
    /\ pc[r] = "enter"
    /\ upc # "wait"
    /\ IF flag
       THEN Leave(r) /\ UNCHANGED active
       ELSE /\ active' = active + 1
            /\ pc' = [pc EXCEPT ![r] = "wait"]
            /\ UNCHANGED <<shape, cancelled, gone, closed>>
    /\ UNCHANGED <<libVars, handleVars, permits, avail, st>>

\* acquireModel, the select: b.admissionCh <- struct{}{}.
Admit(r) ==
    /\ pc[r] = "wait"
    /\ permits < Capacity
    /\ permits' = permits + 1
    /\ pc' = [pc EXCEPT ![r] = "state"]
    /\ UNCHANGED <<libVars, handleVars, active, avail, shape, st, cancelled,
                   gone, closed>>

\* acquireModel, the select: <-admissionCtx.Done() because the caller's
\* context is done, then activeStreams.Add(-1).
WaitCancel(r) ==
    /\ pc[r] = "wait"
    /\ cancelled[r]
    /\ active' = active - 1
    /\ Leave(r)
    /\ UNCHANGED <<libVars, handleVars, permits, avail, st>>

\* acquireModel, the select: <-admissionCtx.Done() because the admission
\* timeout fired (ErrAdmissionTimeout), then activeStreams.Add(-1).
WaitTimeout(r) ==
    /\ pc[r] = "wait"
    /\ active' = active - 1
    /\ Leave(r)
    /\ UNCHANGED <<libVars, handleVars, permits, avail, st>>

\* statePool.acquire, the select: idx := <-p.avail.  Called by
\* Model.Transcribe and by Model.NewStream.  The admission timeout does not
\* apply to this wait: only the caller's context ends it.
StateAcquire(r) ==
    /\ pc[r] = "state"
    /\ \E s \in avail :
          /\ avail' = avail \ {s}
          /\ st' = [st EXCEPT ![r] = s]
    /\ pc' = [pc EXCEPT ![r] = IF shape[r] = "stream" THEN "start" ELSE "run"]
    /\ UNCHANGED <<libVars, handleVars, permits, active, shape, cancelled, gone,
                   closed>>

\* statePool.acquire, the select: <-ctx.Done().  Model.Transcribe or
\* Model.NewStream returns the error; the wrapper releases the permit.  An
\* error before the wait (bad parameters, empty samples) takes the same path.
StateCancel(r) ==
    /\ pc[r] = "state"
    /\ cancelled[r]
    /\ pc' = [pc EXCEPT ![r] = "rel"]
    /\ UNCHANGED <<libVars, handleVars, permits, active, avail, shape, st,
                   cancelled, gone, closed>>

\* Model.Transcribe: whisper.FullWithState returns, with a result or an
\* error.  Nothing interrupts it: the context is not looked at while it
\* runs.  The deferred statePool.release is next.
SyncReturn(r) ==
    /\ pc[r] = "run"
    /\ pc' = [pc EXCEPT ![r] = "relS"]
    /\ UNCHANGED <<libVars, handleVars, permits, active, avail, shape, st,
                   cancelled, gone, closed>>

\* Model.NewStream after it took a state: newStreamVAD and newStreamWithVAD.
\*   - The worker goroutine starts and the caller has the stream.
\*   - newStreamVAD fails: Model.NewStream returns the state and Bucky.NewStream
\*     calls releaseModel.
\*   - It panics (an option function, or the VAD binding): there is no defer
\*     between acquireModel and the return of Model.NewStream, so nothing
\*     releases the permit, the count or the state.
StreamStart(r) ==
    /\ pc[r] = "start"
    /\ \/ pc' = [pc EXCEPT ![r] = "open"]
       \/ pc' = [pc EXCEPT ![r] = "relS"]
       \/ StartCanPanic /\ pc' = [pc EXCEPT ![r] = "panicked"]
    /\ UNCHANGED <<libVars, handleVars, permits, active, avail, shape, st,
                   cancelled, gone, closed>>

\* Stream.run: the worker sees closeC closed, does its final flush and
\* returns; close(s.events) runs.  A send that was blocked on a full events
\* buffer is given up for closeC (emitEvent).
WorkerClose(r) ==
    /\ pc[r] \in {"open", "stuck"}
    /\ closed[r]
    /\ pc' = [pc EXCEPT ![r] = "relS"]
    /\ UNCHANGED <<libVars, handleVars, permits, active, avail, shape, st,
                   cancelled, gone, closed>>

\* Stream.run: a decode fails (process, or the flush in doReset) and the
\* worker calls emitEvent with the terminal EventError.  With room in the
\* events buffer it returns at once; with a full buffer it blocks.
WorkerError(r) ==
    /\ pc[r] = "open"
    /\ \/ pc' = [pc EXCEPT ![r] = "relS"]
       \/ pc' = [pc EXCEPT ![r] = "stuck"]
    /\ UNCHANGED <<libVars, handleVars, permits, active, avail, shape, st,
                   cancelled, gone, closed>>

\* emitEvent: the blocked send of the EventError goes through because the
\* consumer read an event.
WorkerDeliver(r) ==
    /\ pc[r] = "stuck"
    /\ ~gone[r]
    /\ pc' = [pc EXCEPT ![r] = "relS"]
    /\ UNCHANGED <<libVars, handleVars, permits, active, avail, shape, st,
                   cancelled, gone, closed>>

\* statePool.release: p.avail <- ps.idx.  The defer in Model.Transcribe, the
\* error path of Model.NewStream, or the release closure that Stream.run
\* defers.  TranscribeChannels goes on to its second channel, unless the
\* first failed.
StateRelease(r) ==
    /\ pc[r] = "relS"
    /\ avail' = avail \cup {st[r]}
    /\ st' = [st EXCEPT ![r] = NoState]
    /\ \/ pc' = [pc EXCEPT ![r] = "rel"] /\ UNCHANGED shape
       \/ /\ shape[r] = "multi"
          /\ pc' = [pc EXCEPT ![r] = "state"]
          /\ shape' = [shape EXCEPT ![r] = "sync"]
    /\ UNCHANGED <<libVars, handleVars, permits, active, cancelled, gone,
                   closed>>

\* releaseModel: <-b.admissionCh.
Release(r) ==
    /\ pc[r] = "rel"
    /\ permits' = permits - 1
    /\ pc' = [pc EXCEPT ![r] = "dec"]
    /\ UNCHANGED <<libVars, handleVars, active, avail, shape, st, cancelled,
                   gone, closed>>

\* releaseModel: activeStreams.Add(-1).  For a stream, close(s.doneC)
\* follows and Close returns.
CountDown(r) ==
    /\ pc[r] = "dec"
    /\ active' = active - 1
    /\ Leave(r)
    /\ UNCHANGED <<libVars, handleVars, permits, avail, st>>

-----------------------------------------------------------------------------
\* The environment: the request's context is cancelled or passes its deadline.
\* Only the two waits look at it: whisper.FullWithState is not interrupted,
\* and an open stream has no context.
Cancel(r) ==
    /\ pc[r] \in {"enter", "wait", "state"}
    /\ ~cancelled[r]
    /\ cancelled' = [cancelled EXCEPT ![r] = TRUE]
    /\ UNCHANGED <<libVars, handleVars, permits, active, avail, pc, shape, st,
                   gone, closed>>

\* The environment: the consumer stops reading the stream's events.  Only a
\* blocked send notices, so it is modelled from there on.
Abandon(r) ==
    /\ pc[r] = "stuck"
    /\ ~gone[r]
    /\ gone' = [gone EXCEPT ![r] = TRUE]
    /\ UNCHANGED <<libVars, handleVars, permits, active, avail, pc, shape, st,
                   cancelled, closed>>

\* The environment: Stream.Close is called: close(s.closeC).  stream.go:
\* "Caller must call Close exactly once."
CloseCall(r) ==
    /\ pc[r] \in {"open", "stuck"}
    /\ ~closed[r]
    /\ closed' = [closed EXCEPT ![r] = TRUE]
    /\ UNCHANGED <<libVars, handleVars, permits, active, avail, pc, shape, st,
                   cancelled, gone>>

-----------------------------------------------------------------------------
\* Bucky.Unload: b.shutdown.Lock and the shutdownFlag check.
UnloadBegin ==
    /\ upc = "idle"
    /\ hstate # "none"
    /\ expired' = FALSE
    /\ IF flag
       THEN ures' = "already" /\ UNCHANGED upc
       ELSE upc' = "wait" /\ UNCHANGED ures
    /\ UNCHANGED <<libVars, hstate, flag, reqVars>>

\* The environment: the context given to Unload is done.  Unload adds a five
\* second timeout when the caller gave no deadline.
UnloadDeadline ==
    /\ upc # "idle"
    /\ ~expired
    /\ expired' = TRUE
    /\ UNCHANGED <<libVars, hstate, flag, upc, ures, reqVars>>

\* Bucky.Unload: the loop sees activeStreams.Load() = 0, sets shutdownFlag
\* and unlocks.  No request can count up in between: that needs the mutex.
UnloadMark ==
    /\ upc = "wait"
    /\ active = 0
    /\ flag' = TRUE
    /\ upc' = "model"
    /\ UNCHANGED <<libVars, hstate, expired, ures, reqVars>>

\* Bucky.Unload: <-ctx.Done() while the count is above zero.
UnloadBusy ==
    /\ upc = "wait"
    /\ active > 0
    /\ expired
    /\ upc' = "idle"
    /\ ures' = "busy"
    /\ UNCHANGED <<libVars, hstate, flag, expired, reqVars>>

\* Model.Unload: statePool.close frees every state, whether or not it is in
\* p.avail, then whisper.Free.  It does not look at the context and does not
\* wait for anything.
UnloadFree ==
    /\ upc = "model"
    /\ hstate' = "freed"
    /\ avail' = {}
    /\ upc' = "idle"
    /\ ures' = "ok"
    /\ UNCHANGED <<libVars, flag, expired, permits, active, pc, shape, st,
                   cancelled, gone, closed>>

-----------------------------------------------------------------------------
InitStep(i) == InitLoad(i) \/ InitFinish(i)

\* Steps of a request that are certain to be taken once they can be.
RequestStep(r) ==
    \/ Enter(r) \/ Admit(r) \/ WaitCancel(r) \/ WaitTimeout(r)
    \/ StateAcquire(r) \/ StateCancel(r)
    \/ SyncReturn(r) \/ StreamStart(r)
    \/ WorkerClose(r) \/ WorkerDeliver(r)
    \/ StateRelease(r) \/ Release(r) \/ CountDown(r)

UnloadStep == UnloadMark \/ UnloadBusy \/ UnloadFree

Next ==
    \/ \E i \in Inits : InitBegin(i) \/ InitStep(i)
    \/ NewCall \/ NewCheck \/ NewLoad
    \/ \E r \in Requests :
          \/ \E s \in {"sync", "multi", "stream"} : Call(r, s)
          \/ RequestStep(r)
          \/ WorkerError(r)
          \/ Cancel(r) \/ Abandon(r) \/ CloseCall(r)
    \/ UnloadBegin
    \/ UnloadDeadline
    \/ UnloadStep

\* Code that has started keeps running, and timers that are armed fire.  New
\* calls, cancellation, a consumer that stops reading and the start of Unload
\* are up to the environment and may never happen.
Fairness ==
    /\ \A i \in Inits : WF_vars(InitStep(i))
    /\ WF_vars(NewLoad)
    \* sync.Mutex does not starve a waiter: a New waiting for initMu gets it
    \* between two Init calls, and a request waiting for b.shutdown gets it
    \* between two Unload calls.
    /\ SF_vars(NewCheck)
    /\ \A r \in Requests : SF_vars(Enter(r))
    /\ \A r \in Requests : WF_vars(RequestStep(r))
    \* A channel serves its blocked receivers in the order they arrived: a
    \* request waiting for a state is not passed over for ever.
    /\ \A r \in Requests : SF_vars(StateAcquire(r))
    \* The cancellation assumption for streams.  A stream has no context of
    \* its own; only Close ends one that has not failed.
    /\ OwnersClose => \A r \in Requests : WF_vars(CloseCall(r))
    /\ WF_vars(UnloadStep)
    /\ WF_vars(UnloadDeadline)

Spec == Init /\ [][Next]_vars /\ Fairness

-----------------------------------------------------------------------------
(* Safety.  Each of these must hold in every reachable state. *)

\* init.go: one Init at a time (initMu is held from the first line of Init
\* to its return).
InitExclusive ==
    /\ Cardinality({i \in Inits : ipc[i] # "idle"}) <= 1
    /\ initLock = (\E i \in Inits : ipc[i] # "idle")

\* init.go: "If initialization fails, subsequent calls will retry".  A
\* failed Init leaves the library loaded or not, but never done, and the
\* mutex free.
InitRetryable ==
    /\ initDone => libLoaded
    /\ (\A i \in Inits : ipc[i] = "idle") /\ ~initDone
          => \A i \in Inits : ENABLED InitBegin(i)

\* New never builds a handle on a library whose Init has not finished: it
\* waits for a running Init and goes on only when initDone is set.
NewAfterInit == (npc = "load" \/ hstate # "none") => initDone

\* 20.8.2: "Admission can include queued work".  Never more operations
\* admitted than NSeqMax + QueueDepth.
CapacityRespected == Cardinality(Holders) <= Capacity

\* 20.8.2: "Release admission and state on success, error and
\* cancellation."  The permits taken are exactly those of the requests that
\* own one; a permit that nobody will give back, or one given back twice,
\* makes the two differ.  (Needs StartCanPanic = FALSE, and so do the next
\* three.)
PermitsMatchHolders == permits = Cardinality(Holders)

\* Bucky.activeStreams counts exactly the requests between its Add(1) and
\* its Add(-1).
CounterMatchesCounted == active = Cardinality(Counted)

\* 20.8.2: "Each active transcription needs an isolated state."  No state
\* is held by two requests, none is both held and available, and while the
\* handle is loaded none is lost.
StatesIsolated ==
    /\ \A r1, r2 \in Requests : r1 # r2 /\ st[r1] # NoState => st[r1] # st[r2]
    /\ \A r \in Requests : st[r] \notin avail
    /\ hstate = "ready" => avail \cup {st[r] : r \in Owners} = States

\* 20.8.2: "waiting callers do not each allocate a state."  A state is held
\* only by a request that also holds a permit, and only from the moment it
\* is taken to the moment it is returned.
StateUnderPermit ==
    \A r \in Requests :
        (st[r] # NoState) = (pc[r] \in {"run", "start", "open", "stuck", "relS"})

\* 20.8.2: "Release admission and state on success, error and
\* cancellation ... A terminal worker error also releases resources."  When
\* every request has returned to its caller and no stream is open, nothing
\* is held.
QuiescentClean ==
    (\A r \in Requests : pc[r] \in {"idle", "enter", "panicked"})
    => /\ permits = 0
       /\ active = 0
       /\ hstate = "ready" => avail = States

\* 20.8.2: "A live SDK stream holds both until its worker exits."  The
\* permit and the state cover every native call.
PermitCoversNativeWork ==
    \A r \in Requests : NativeWork(r) => r \in Holders /\ st[r] # NoState

\* Once the handle is marked unloaded, no request is counted, waiting,
\* admitted or running.
NoRequestAfterMarked ==
    flag => Counted = {} /\ permits = 0 /\ \A r \in Requests : ~NativeWork(r)

\* 20.8.2: "prevent unload from destroying a context in use."  Model.Unload
\* frees every state and the context: by then none is held and no native
\* call runs.
NoUseAfterFree ==
    hstate = "freed" => Owners = {} /\ \A r \in Requests : ~NativeWork(r)

\* A handle that is marked unloaded has been freed or is being freed.
MarkedMeansFreed == flag => hstate = "freed" \/ upc = "model"

\* An Unload that reports success has freed the native context.
UnloadOkMeansFreed == ures = "ok" => hstate = "freed"

-----------------------------------------------------------------------------
(* Rules the code is known to break; BuckyKnown.cfg lists them. *)

\* 20.5.3: "Propagate cancellation into waits".  A request whose context is
\* done is not held up by Unload's wait.
EntryHonoursCancel ==
    \A r \in Requests : ~(pc[r] = "enter" /\ cancelled[r] /\ upc = "wait")

-----------------------------------------------------------------------------
(* Liveness.  Checked under Fairness. *)

\* A New that waits for a running Init returns.
NewReturns == npc # "idle" ~> npc = "idle"

\* A request waiting for the lock or for a permit is admitted, refused,
\* cancelled or timed out.
EntryEnds == \A r \in Requests : pc[r] = "enter" ~> pc[r] # "enter"
WaitEnds == \A r \in Requests : pc[r] = "wait" ~> pc[r] # "wait"

\* A stream whose Close was called releases everything.
ClosedStreamEnds == \A r \in Requests : closed[r] ~> pc[r] = "idle"

\* 20.8.2: "A terminal worker error also releases resources."  20.5.3: "A
\* consumer that stops reading must signal cancellation so a blocked send
\* cannot strand the operation."  For a stream that signal is Close; this
\* needs OwnersClose = TRUE.
FailedStreamEnds == \A r \in Requests : pc[r] = "stuck" ~> pc[r] = "idle"

\* A request waiting for a state gets one or is cancelled, and every request
\* ends.  (Need OwnersClose = TRUE: the admission timeout does not bound the
\* wait for a state, and nothing but Close ends an open stream.)
StateWaitEnds == \A r \in Requests : pc[r] = "state" ~> pc[r] # "state"
RequestEnds == \A r \in Requests : pc[r] # "idle" ~> pc[r] = "idle"

\* Unload returns, with success or an error.
UnloadEnds == upc # "idle" ~> upc = "idle"
=============================================================================
