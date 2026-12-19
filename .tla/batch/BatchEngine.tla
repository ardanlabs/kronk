---------------------------- MODULE BatchEngine ----------------------------
(***************************************************************************)
(* A model of the generation batch engine in sdk/kronk/model: submission,  *)
(* the request queue, slot ownership, cancellation, finish, delivery to a  *)
(* slow consumer, and stop.  The code is batchgen_engine.go,               *)
(* batchgen_schedule.go, batchgen_finish.go, batchgen_delivery.go and      *)
(* batchgen_shutdown.go, plus Model.chatStreaming (with the deferred       *)
(* function of its goroutine) and submitToBatchEngine in chat.go.  Manual  *)
(* sections 20.5.3 and 20.5.4 state the rules; the invariants at the end   *)
(* of this file are those rules.                                           *)
(*                                                                         *)
(* The engine loop is one goroutine.  The other goroutines are the         *)
(* callers that submit, the caller of stop, one delivery worker for each   *)
(* parked slot, and the consumers that read the streams and cancel.  An    *)
(* engine action is the work the loop does between two points where it     *)
(* touches state another goroutine can see (a request context, a stream,   *)
(* the request queue, a worker's done channel, the shutdown channel, the   *)
(* stopped flag, the stream counter).  The other actions are one mutex     *)
(* section, one atomic operation or one channel operation.  The comment    *)
(* on each action names the Go code it stands for.  When that code         *)
(* changes, change the action with it.                                     *)
(*                                                                         *)
(* Five things are folded into one step.  finishSlot reads the request     *)
(* context several times; the model reads it once.  releaseSlot and        *)
(* failJob lower the stream counter and then close the stream; the model   *)
(* does both at once.  A worker closes its done channel and then wakes     *)
(* the loop; the model does both at once.  drainSlots fails the waiting    *)
(* jobs one after another; the model fails them together.  With MTP,       *)
(* finishSlot called while the slots consume the shared target outputs     *)
(* (consumeTargetOutputs) only marks the slot inactive (finishPending),    *)
(* and the loop calls finishSlotNow for it once every slot has consumed    *)
(* them; the model finishes the slot at once.  In between the loop works   *)
(* only on other slots, and finishSlotNow reads the context, the stopped   *)
(* flag and the stream itself; CommitBatch visits slots in any order,      *)
(* which covers that.                                                      *)
(*                                                                         *)
(* Left out on purpose: tokens, sampling, parsers and the content of a     *)
(* response (a stream carries "delta", "final" and "err"); how many        *)
(* tokens a prompt has (prefill is one decode); the max_reasoning_tokens   *)
(* budget, which can only fail a slot; the reasoning recovery checkpoint,  *)
(* host memory that only a resident sequence carries on; media             *)
(* preparation and the isolated media decode; speculative decoding,        *)
(* including a finish it defers and the MTP draft and mirror batches       *)
(* that several slots share (a failed one disables MTP for every slot in   *)
(* it and fails only a slot whose draft sequence cannot be cleared, so     *)
(* SlotErrors covers it); IMC, except that a job holds one session         *)
(* reservation until the slot releases it (.tla/imc covers the rest; the   *)
(* code may give the reservation back sooner, at publication or with a     *)
(* deferred snapshot, and chatJob.releaseIMCReservation makes every later  *)
(* release do nothing); the steps of IMC preparation and of                *)
(* finishStartSlot, except that they can fail a prefilling slot;           *)
(* output-free decodes that are still in flight when the next step starts  *)
(* (waitForPendingDecode); which free slot fillSlots prefers               *)
(* (matchResident); a failed prepareChat, which never reaches the engine;  *)
(* the timeout of the context given to stop; and Model.Unload after stop   *)
(* returns (.tla/admission covers it).  The stream buffer is ChanCap, not  *)
(* 32.                                                                     *)
(*                                                                         *)
(* The engine does not limit how many jobs wait.  requestQ is bounded,     *)
(* but fillSlots moves it into pendingJobs, which is not.  The limit of    *)
(* nseq-max x queue-depth admitted requests is kept by Kronk's admission   *)
(* permits (.tla/admission), so no rule here states it.                    *)
(*                                                                         *)
(* Run:  the command is at the top of BatchEngine.cfg, BatchEngineLive.cfg *)
(* and BatchEngineLiveQueue.cfg                                            *)
(***************************************************************************)
EXTENDS Integers, Sequences, FiniteSets

CONSTANTS
    Slots,          \* generation slots (NSeqMax)
    Jobs,           \* chat requests
    NoJob,
    QueueCap,       \* capacity of batchEngine.requestQ
    ChanCap,        \* buffer of one response stream (streamChBuffer)
    MaxDeltas,      \* most "delta" responses one job produces
    SlotErrors,     \* TRUE: a slot can fail on its own (start, prepare, staging, sampling, MTP)
    DecodeCanFail,  \* TRUE: the shared llama decode can fail
    Stuck           \* jobs whose consumer may stop reading and never cancel

ASSUME /\ QueueCap \in Nat \ {0}
       /\ ChanCap \in Nat \ {0}
       /\ MaxDeltas \in Nat
       /\ SlotErrors \in BOOLEAN
       /\ DecodeCanFail \in BOOLEAN
       /\ Stuck \subseteq Jobs
       /\ NoJob \notin Jobs

VARIABLES
    \* One request.
    jpc,          \* jpc[j]: where job j is
    cancelled,    \* cancelled[j]: job.ctx is done
    ch,           \* ch[j]: responses buffered in the job's stream (job.ch)
    pend,         \* pend[j]: job.pending, responses the stream had no room for
    term,         \* term[j]: terminal responses put on the stream so far
    late,         \* late[j]: a response was put on the stream after a terminal one
    closes,       \* closes[j]: how many times the stream was closed
    delta,        \* delta[j]: "delta" responses produced so far
    resv,         \* resv[j]: the job's IMC session reservation
    result,       \* result[j]: how the engine ended the job
    streams,      \* Model.activeStreams
    \* One slot.
    sjob,         \* sjob[s]: slot.job
    sactive,      \* sactive[s]: slot.active
    sphase,       \* sphase[s]: "prefill" until prefillDone, then "gen"
    sdeliv,       \* sdeliv[s]: slot.delivery # nil (the slot is parked)
    dfin,         \* dfin[s]: what the parked slot does when delivery ends
    quar,         \* quar[s]: batchEngine.batchReleased[s]
    resident,     \* resident[s]: the job that left a resident sequence on s
    \* One delivery worker (the goroutine started by parkDelivery).
    worker,       \* worker[s]: "run" until it closes slotDelivery.done
    wjob,         \* wjob[s]: the job whose stream the worker sends on
    wbuf,         \* wbuf[s]: the responses the worker still has to send
    derr,         \* derr[s]: slotDelivery.err
    \* The engine loop.
    epc,          \* where processLoop is
    todo,         \* slots the current pass over e.slots has not visited
    requestQ,     \* batchEngine.requestQ
    pendingJobs,  \* batchEngine.pendingJobs
    fillQ,        \* pending jobs the current fillSlots pass has not visited
    assembling,   \* batchEngine.batchAssembling
    rows,         \* <<slot, job>> rows staged in the shared batch
    prefPicked,   \* this batch already chose its prefill slot
    wake,         \* a token is in batchEngine.wakeCh
    \* stop.
    stopped,      \* batchEngine.stopped
    admClosed,    \* admissionCh is closed
    shutClosed,   \* shutdownCh is closed
    spc           \* where stop is

chanVars  == <<ch, pend, term, late>>
acctVars  == <<jpc, closes, resv, result, streams, delta>>
slotVars  == <<sjob, sactive, sphase, sdeliv, dfin, quar, resident>>
workVars  == <<worker, wjob, wbuf, derr>>
queueVars == <<requestQ, pendingJobs, fillQ>>
stopVars  == <<stopped, admClosed, shutClosed, spc>>

vars == <<chanVars, acctVars, cancelled, slotVars, workVars, queueVars,
          epc, todo, assembling, rows, prefPicked, wake, stopVars>>

Events == {"delta", "final", "err"}
Range(q) == {q[i] : i \in DOMAIN q}

TypeOK ==
    /\ jpc \in [Jobs -> {"new", "submit", "select", "queued", "pending", "slot", "closed"}]
    /\ cancelled \in [Jobs -> BOOLEAN]
    /\ ch \in [Jobs -> Seq(Events)]
    /\ \A j \in Jobs : Len(ch[j]) <= ChanCap
    /\ pend \in [Jobs -> Seq(Events)]
    /\ term \in [Jobs -> Nat]
    /\ late \in [Jobs -> BOOLEAN]
    /\ closes \in [Jobs -> Nat]
    /\ delta \in [Jobs -> 0..MaxDeltas]
    /\ resv \in [Jobs -> {"none", "held", "freed"}]
    /\ result \in [Jobs -> {"none", "ok", "cancel", "err"}]
    /\ streams \in Int
    /\ sjob \in [Slots -> Jobs \cup {NoJob}]
    /\ sactive \in [Slots -> BOOLEAN]
    /\ sphase \in [Slots -> {"idle", "prefill", "gen", "fin"}]
    /\ sdeliv \in [Slots -> BOOLEAN]
    /\ dfin \in [Slots -> {"none", "data", "ok", "err"}]
    /\ quar \in [Slots -> BOOLEAN]
    /\ resident \in [Slots -> Jobs \cup {NoJob}]
    /\ worker \in [Slots -> {"none", "run", "done"}]
    /\ wjob \in [Slots -> Jobs \cup {NoJob}]
    /\ wbuf \in [Slots -> Seq(Events)]
    /\ derr \in [Slots -> {"none", "cancel", "shutdown"}]
    /\ epc \in {"top", "idle", "release", "fill", "stage", "commit", "failed",
                "drain", "exited"}
    /\ todo \subseteq Slots
    /\ requestQ \in Seq(Jobs) /\ Len(requestQ) <= QueueCap
    /\ pendingJobs \in Seq(Jobs)
    /\ fillQ \in Seq(Jobs)
    /\ assembling \in BOOLEAN
    /\ rows \subseteq Slots \X Jobs
    /\ prefPicked \in BOOLEAN
    /\ wake \in BOOLEAN
    /\ stopped \in BOOLEAN
    /\ admClosed \in BOOLEAN
    /\ shutClosed \in BOOLEAN
    /\ spc \in {"run", "close", "lock", "wait", "done"}

Init ==
    /\ jpc = [j \in Jobs |-> "new"]
    /\ cancelled = [j \in Jobs |-> FALSE]
    /\ ch = [j \in Jobs |-> <<>>]
    /\ pend = [j \in Jobs |-> <<>>]
    /\ term = [j \in Jobs |-> 0]
    /\ late = [j \in Jobs |-> FALSE]
    /\ closes = [j \in Jobs |-> 0]
    /\ delta = [j \in Jobs |-> 0]
    /\ resv = [j \in Jobs |-> "none"]
    /\ result = [j \in Jobs |-> "none"]
    /\ streams = 0
    /\ sjob = [s \in Slots |-> NoJob]
    /\ sactive = [s \in Slots |-> FALSE]
    /\ sphase = [s \in Slots |-> "idle"]
    /\ sdeliv = [s \in Slots |-> FALSE]
    /\ dfin = [s \in Slots |-> "none"]
    /\ quar = [s \in Slots |-> FALSE]
    /\ resident = [s \in Slots |-> NoJob]
    /\ worker = [s \in Slots |-> "none"]
    /\ wjob = [s \in Slots |-> NoJob]
    /\ wbuf = [s \in Slots |-> <<>>]
    /\ derr = [s \in Slots |-> "none"]
    /\ epc = "top"
    /\ todo = {}
    /\ requestQ = <<>>
    /\ pendingJobs = <<>>
    /\ fillQ = <<>>
    /\ assembling = FALSE
    /\ rows = {}
    /\ prefPicked = FALSE
    /\ wake = FALSE
    /\ stopped = FALSE
    /\ admClosed = FALSE
    /\ shutClosed = FALSE
    /\ spc = "run"

-----------------------------------------------------------------------------
(* Building blocks.  None of these is an action on its own. *)

\* failJob, and a refused submit (the deferred function in chatStreaming's
\* goroutine, when submitToBatchEngine returns an error): release the
\* reservation, lower the stream counter, send one error response and close
\* the stream.  These jobs never sent anything, so the stream has room.
\* What a closed stream still buffers is the consumer's; the model forgets it.
FailJobs(D) ==
    LET put(j) == j \in D /\ Len(ch[j]) < ChanCap
    IN  /\ ch' = [j \in Jobs |-> IF j \in D THEN <<>> ELSE ch[j]]
        /\ term' = [j \in Jobs |-> IF put(j) THEN term[j] + 1 ELSE term[j]]
        /\ late' = [j \in Jobs |-> late[j] \/ (put(j) /\ term[j] > 0)]
        /\ resv' = [j \in Jobs |-> IF j \in D /\ resv[j] = "held" THEN "freed" ELSE resv[j]]
        /\ closes' = [j \in Jobs |-> IF j \in D THEN closes[j] + 1 ELSE closes[j]]
        /\ jpc' = [j \in Jobs |-> IF j \in D THEN "closed" ELSE jpc[j]]
        /\ result' = [j \in Jobs |->
                        IF j \in D THEN (IF cancelled[j] THEN "cancel" ELSE "err")
                        ELSE result[j]]
        /\ streams' = streams - Cardinality(D)
        /\ UNCHANGED <<pend, delta>>

\* parkDelivery: hand job.pending to a new worker and take the slot out of
\* engine work.  fin is "data" for a slot that goes on generating afterwards
\* (finish = nil), "ok" or "err" for a slot whose finish waits for delivery.
\* An error is final from here on: whatever delivery does, the job has failed.
ParkSlot(s, j, buf, fin) ==
    /\ sjob' = [sjob EXCEPT ![s] = j]
    /\ sactive' = [sactive EXCEPT ![s] = FALSE]
    /\ sphase' = [sphase EXCEPT ![s] = IF fin = "data" THEN @ ELSE "fin"]
    /\ sdeliv' = [sdeliv EXCEPT ![s] = TRUE]
    /\ dfin' = [dfin EXCEPT ![s] = fin]
    /\ quar' = [quar EXCEPT ![s] = @ \/ (fin # "data" /\ assembling)]
    /\ worker' = [worker EXCEPT ![s] = "run"]
    /\ wjob' = [wjob EXCEPT ![s] = j]
    /\ wbuf' = [wbuf EXCEPT ![s] = buf]
    /\ derr' = [derr EXCEPT ![s] = "none"]
    /\ pend' = [pend EXCEPT ![j] = <<>>]
    /\ jpc' = [jpc EXCEPT ![j] = "slot"]
    /\ result' = [result EXCEPT ![j] = IF fin = "err" THEN "err" ELSE @]
    /\ UNCHANGED <<ch, term, late, closes, resv, streams, delta, resident>>

\* completeSlot and releaseSlot: everything the slot and the job own is given
\* back, in the order the code uses.  sent is the terminal response this step
\* put on the stream itself, or "none".  finishResidentSequence may keep the
\* sequence only after a delivered success with a live context and no batch
\* being assembled; drainSlots clears it in any case.  What a closed stream
\* still buffers is the consumer's; the model forgets it, and the job's count
\* of responses with it.
ReleaseSlot(s, j, delivered, sent) ==
    /\ ch' = [ch EXCEPT ![j] = <<>>]
    /\ delta' = [delta EXCEPT ![j] = 0]
    /\ term' = IF sent = "none" THEN term ELSE [term EXCEPT ![j] = @ + 1]
    /\ late' = IF sent = "none" THEN late ELSE [late EXCEPT ![j] = @ \/ term[j] > 0]
    /\ pend' = [pend EXCEPT ![j] = <<>>]
    /\ \E keep \in (IF delivered /\ ~cancelled[j] /\ ~assembling /\ epc # "drain"
                    THEN BOOLEAN ELSE {FALSE}) :
           resident' = [resident EXCEPT ![s] = IF keep THEN j ELSE NoJob]
    /\ resv' = [resv EXCEPT ![j] = IF @ = "held" THEN "freed" ELSE @]
    \* slot.reset
    /\ sjob' = [sjob EXCEPT ![s] = NoJob]
    /\ sactive' = [sactive EXCEPT ![s] = FALSE]
    /\ sphase' = [sphase EXCEPT ![s] = "idle"]
    /\ sdeliv' = [sdeliv EXCEPT ![s] = FALSE]
    /\ dfin' = [dfin EXCEPT ![s] = "none"]
    /\ quar' = [quar EXCEPT ![s] = @ \/ assembling]
    \* A worker that has returned is forgotten with the slotDelivery.
    /\ IF worker[s] = "done"
       THEN /\ worker' = [worker EXCEPT ![s] = "none"]
            /\ wjob' = [wjob EXCEPT ![s] = NoJob]
            /\ wbuf' = [wbuf EXCEPT ![s] = <<>>]
            /\ derr' = [derr EXCEPT ![s] = "none"]
       ELSE UNCHANGED workVars
    \* activeStreams.Add(-1), then close(job.ch)
    /\ streams' = streams - 1
    /\ closes' = [closes EXCEPT ![j] = @ + 1]
    /\ jpc' = [jpc EXCEPT ![j] = "closed"]
    /\ result' = [result EXCEPT ![j] =
                    IF delivered THEN "ok" ELSE IF cancelled[j] THEN "cancel" ELSE "err"]

\* finishSlot for an active slot.  ok is TRUE for a normal end of generation
\* (err = nil) and FALSE for an error or a cancellation.
\*
\* chatJob.send refuses a cancelled job; sendErrorResponse then tries the
\* stream once without blocking.  For a live job the response goes on the
\* stream if nothing is pending and there is room, else it joins job.pending.
\* With something pending, finishSlot parks the slot unless the engine is
\* stopping or the job is cancelled; then it drops job.pending and releases.
Finish(s, j, ok) ==
    LET canc   == cancelled[j]
        ev     == IF ok THEN "final" ELSE "err"
        room   == Len(ch[j]) < ChanCap
        direct == room /\ (IF canc THEN ~ok ELSE pend[j] = <<>>)
        pend1  == IF ~canc /\ ~direct THEN Append(pend[j], ev) ELSE pend[j]
    IN  IF pend1 # <<>> /\ ~stopped /\ ~canc
        THEN ParkSlot(s, j, pend1, IF ok THEN "ok" ELSE "err")
        ELSE ReleaseSlot(s, j, ok /\ direct /\ ~canc, IF direct THEN ev ELSE "none")

\* The step leaves every job, stream, slot and worker as it is.
Skip == UNCHANGED <<chanVars, acctVars, slotVars, workVars>>

-----------------------------------------------------------------------------
(* Callers. *)

\* Model.chatStreaming: activeStreams.Add(1) and prepareChat, which may
\* reserve an IMC session.  Every job holds a reservation here; a job without
\* one behaves the same with the release steps doing nothing.
Start(j) ==
    /\ jpc[j] = "new"
    /\ jpc' = [jpc EXCEPT ![j] = "submit"]
    /\ streams' = streams + 1
    /\ resv' = [resv EXCEPT ![j] = "held"]
    /\ UNCHANGED <<chanVars, closes, result, delta, cancelled, slotVars, workVars,
                   queueVars, epc, todo, assembling, rows, prefPicked, wake, stopVars>>

\* batchEngine.submit: admissionMu.RLock and the check of stopped.  A caller
\* that is refused releases its reservation and ends its own stream; the
\* engine never saw the job.
SubmitEnter(j) ==
    /\ jpc[j] = "submit"
    /\ IF stopped
       THEN FailJobs({j})
       ELSE /\ jpc' = [jpc EXCEPT ![j] = "select"]
            /\ UNCHANGED <<chanVars, closes, resv, result, streams, delta>>
    /\ UNCHANGED <<cancelled, slotVars, workVars, queueVars, epc, todo,
                   assembling, rows, prefPicked, wake, stopVars>>

\* batchEngine.submit: the select, with the read lock held.  When more than
\* one case is ready Go picks any of them.
SubmitSelect(j) ==
    /\ jpc[j] = "select"
    /\ \/ /\ Len(requestQ) < QueueCap
          /\ requestQ' = Append(requestQ, j)
          /\ jpc' = [jpc EXCEPT ![j] = "queued"]
          /\ wake' = TRUE
          /\ UNCHANGED <<chanVars, closes, resv, result, streams, delta>>
       \/ /\ admClosed \/ cancelled[j]
          /\ FailJobs({j})
          /\ UNCHANGED <<requestQ, wake>>
    /\ UNCHANGED <<cancelled, slotVars, workVars, pendingJobs, fillQ, epc,
                   todo, assembling, rows, prefPicked, stopVars>>

\* The request context is cancelled or its deadline passes.
Cancel(j) ==
    /\ jpc[j] \notin {"new", "closed"}
    /\ ~cancelled[j]
    /\ cancelled' = [cancelled EXCEPT ![j] = TRUE]
    /\ UNCHANGED <<chanVars, acctVars, slotVars, workVars, queueVars, epc,
                   todo, assembling, rows, prefPicked, wake, stopVars>>

\* The consumer receives one response from its stream.
Read(j) ==
    /\ ch[j] # <<>>
    /\ ch' = [ch EXCEPT ![j] = Tail(@)]
    /\ UNCHANGED <<pend, term, late, acctVars, cancelled, slotVars, workVars,
                   queueVars, epc, todo, assembling, rows, prefPicked, wake, stopVars>>

-----------------------------------------------------------------------------
(* The delivery worker: the goroutine in parkDelivery. *)

WorkerEnd(s, e) ==
    /\ worker' = [worker EXCEPT ![s] = "done"]
    /\ derr' = [derr EXCEPT ![s] = e]
    /\ wake' = TRUE
    /\ UNCHANGED <<wjob, wbuf, chanVars>>

Deliver(s) ==
    LET j == wjob[s]
    IN  /\ worker[s] = "run"
        /\ \/ /\ wbuf[s] # <<>>
              /\ Len(ch[j]) < ChanCap
              /\ ch' = [ch EXCEPT ![j] = Append(@, Head(wbuf[s]))]
              /\ term' = [term EXCEPT ![j] = IF Head(wbuf[s]) = "delta" THEN @ ELSE @ + 1]
              /\ late' = [late EXCEPT ![j] = @ \/ term[j] > 0]
              /\ wbuf' = [wbuf EXCEPT ![s] = Tail(@)]
              /\ UNCHANGED <<pend, worker, wjob, derr, wake>>
           \/ wbuf[s] # <<>> /\ cancelled[j] /\ WorkerEnd(s, "cancel")
           \/ wbuf[s] # <<>> /\ shutClosed /\ WorkerEnd(s, "shutdown")
           \/ wbuf[s] = <<>> /\ WorkerEnd(s, "none")
        /\ UNCHANGED <<acctVars, cancelled, slotVars, queueVars, epc, todo,
                       assembling, rows, prefPicked, stopVars>>

\* context.AfterFunc(job.ctx, e.wake), armed for every pending job while the
\* loop sleeps.
CtxWake ==
    /\ epc = "idle"
    /\ ~wake
    /\ \E j \in Range(pendingJobs) : cancelled[j]
    /\ wake' = TRUE
    /\ UNCHANGED <<chanVars, acctVars, cancelled, slotVars, workVars,
                   queueVars, epc, todo, assembling, rows, prefPicked, stopVars>>

-----------------------------------------------------------------------------
(* The engine loop. *)

\* hasRunnableSlots.
Runnable ==
    \/ \E s \in Slots : sdeliv[s] /\ worker[s] = "done"
    \/ \E s \in Slots : ~sdeliv[s] /\ (sactive[s] \/ pendingJobs # <<>>)
    \/ \E j \in Range(pendingJobs) : cancelled[j]

\* processLoop: the shutdown check and the choice between a batch and
\* sleeping.  beginBatch clears the batch and batchReleased.  A pass over
\* e.slots visits only the slots it can do something for; todo is that set.
Loop ==
    /\ epc = "top"
    /\ IF shutClosed
       THEN /\ epc' = "drain"
            /\ todo' = {s \in Slots : sjob[s] # NoJob \/ resident[s] # NoJob}
            /\ UNCHANGED <<quar, rows, prefPicked>>
       ELSE IF Runnable \/ requestQ # <<>>
       THEN /\ epc' = "release"
            /\ todo' = {s \in Slots : sactive[s] \/ sdeliv[s]}
            /\ quar' = [s \in Slots |-> FALSE]
            /\ rows' = {}
            /\ prefPicked' = FALSE
       ELSE /\ epc' = "idle"
            /\ UNCHANGED <<todo, quar, rows, prefPicked>>
    /\ UNCHANGED <<chanVars, acctVars, cancelled, sjob, sactive, sphase,
                   sdeliv, dfin, resident, workVars, queueVars, assembling, wake, stopVars>>

\* processLoop: the select the loop sleeps in.
LoopWait ==
    /\ epc = "idle"
    /\ epc' = "top"
    /\ \/ /\ shutClosed
          /\ UNCHANGED <<requestQ, pendingJobs, jpc, wake>>
       \/ /\ requestQ # <<>>
          /\ pendingJobs' = Append(pendingJobs, Head(requestQ))
          /\ requestQ' = Tail(requestQ)
          /\ jpc' = [jpc EXCEPT ![Head(requestQ)] = "pending"]
          /\ UNCHANGED wake
       \/ /\ wake
          /\ wake' = FALSE
          /\ UNCHANGED <<requestQ, pendingJobs, jpc>>
    /\ UNCHANGED <<chanVars, closes, resv, result, streams, delta, cancelled,
                   slotVars, workVars, fillQ, todo, assembling, rows, prefPicked, stopVars>>

\* resumeDelivery for a slot that parked with finish = nil and whose worker
\* delivered everything: the slot is eligible for engine work again.
Unpark(s) ==
    /\ sdeliv' = [sdeliv EXCEPT ![s] = FALSE]
    /\ sactive' = [sactive EXCEPT ![s] = TRUE]
    /\ dfin' = [dfin EXCEPT ![s] = "none"]
    /\ worker' = [worker EXCEPT ![s] = "none"]
    /\ wjob' = [wjob EXCEPT ![s] = NoJob]
    /\ UNCHANGED <<sjob, sphase, quar, resident, wbuf, derr, chanVars, acctVars>>

\* releaseCanceledSlots, one slot: resume a slot whose worker has returned,
\* finish a cancelled slot, park a slot that has responses pending.
ReleaseCanceled(s) ==
    LET j == sjob[s]
    IN  /\ epc = "release"
        /\ s \in todo
        /\ todo' = todo \ {s}
        /\ IF sdeliv[s]
           THEN IF worker[s] # "done" THEN Skip
                ELSE IF dfin[s] # "data"
                THEN ReleaseSlot(s, j, dfin[s] = "ok" /\ derr[s] = "none", "none")
                ELSE IF derr[s] # "none" \/ cancelled[j] THEN Finish(s, j, FALSE)
                ELSE Unpark(s)
           ELSE IF sactive[s]
           THEN IF cancelled[j] THEN Finish(s, j, FALSE)
                ELSE IF pend[j] # <<>> THEN ParkSlot(s, j, pend[j], "data")
                ELSE Skip
           ELSE Skip
        /\ UNCHANGED <<cancelled, queueVars, epc, assembling, rows,
                       prefPicked, wake, stopVars>>

\* admitBatch: batchAssembling = true, then the start of fillSlots, which
\* moves everything in requestQ to pendingJobs.
AdmitBatch ==
    /\ epc = "release"
    /\ todo = {}
    /\ epc' = "fill"
    /\ assembling' = TRUE
    /\ fillQ' = pendingJobs \o requestQ
    /\ pendingJobs' = <<>>
    /\ requestQ' = <<>>
    /\ jpc' = [j \in Jobs |-> IF j \in Range(requestQ) THEN "pending" ELSE jpc[j]]
    /\ UNCHANGED <<chanVars, closes, resv, result, streams, delta, cancelled,
                   slotVars, workVars, todo, rows, prefPicked, wake, stopVars>>

\* startSlot succeeds: reset, bind the job, and consume or clear whatever
\* resident sequence the slot held.
StartSlot(s, j) ==
    /\ sjob' = [sjob EXCEPT ![s] = j]
    /\ sactive' = [sactive EXCEPT ![s] = TRUE]
    /\ sphase' = [sphase EXCEPT ![s] = "prefill"]
    /\ resident' = [resident EXCEPT ![s] = NoJob]
    /\ jpc' = [jpc EXCEPT ![j] = "slot"]
    /\ UNCHANGED <<sdeliv, dfin, quar, workVars, chanVars, closes, resv, result,
                   streams, delta>>

\* fillSlots, one pending job: fail it if cancelled, start it on a slot that
\* is neither active, parked, nor released while this batch is assembling
\* (slotAvailable), or keep it pending.  startSlot can fail and finish the
\* slot at once.  slotAvailable also refuses a slot with finishPending set;
\* the loop clears that flag in the batch that set it, so fillSlots never
\* sees it.
FillSlots ==
    /\ epc = "fill"
    /\ IF fillQ = <<>>
       THEN /\ epc' = "stage"
            /\ todo' = {s \in Slots : sactive[s]}
            /\ Skip
            /\ UNCHANGED <<fillQ, pendingJobs>>
       ELSE LET j    == Head(fillQ)
                free == {s \in Slots : ~sactive[s] /\ ~sdeliv[s] /\ ~quar[s]}
            IN  /\ fillQ' = Tail(fillQ)
                /\ UNCHANGED <<epc, todo>>
                /\ IF cancelled[j]
                   THEN /\ FailJobs({j})
                        /\ UNCHANGED <<slotVars, workVars, pendingJobs>>
                   ELSE IF free = {}
                   THEN /\ pendingJobs' = Append(pendingJobs, j)
                        /\ Skip
                   ELSE /\ \E s \in free :
                             \/ StartSlot(s, j)
                             \/ SlotErrors /\ Finish(s, j, FALSE)
                        /\ UNCHANGED pendingJobs
    /\ UNCHANGED <<cancelled, requestQ, assembling, rows, prefPicked, wake, stopVars>>

\* stageGeneration and stageTextPrefill, one slot.  Every generating slot
\* adds a row; one prefilling slot per batch does.  Both check the request
\* context first, and addPrefillChunk also checks shutdownCh.
\*
\* A prefilling slot can also fail on its own while the batch is assembled:
\* in advanceIMCPreparation or resumeMediaSetup (admitBatch), in
\* finishStartSlot when its preparation ends, or in addPrefillChunk.  Only
\* that slot is finished.  The model lets it happen at any point of this
\* pass; in the code the first two come before stageGeneration.
Stage(s) ==
    LET j == sjob[s]
    IN  /\ epc = "stage"
        /\ s \in todo
        /\ todo' = todo \ {s}
        /\ IF sphase[s] = "gen"
           THEN IF cancelled[j]
                THEN Finish(s, j, FALSE) /\ UNCHANGED <<rows, prefPicked>>
                ELSE \/ /\ rows' = rows \cup {<<s, j>>}
                        /\ Skip
                        /\ UNCHANGED prefPicked
                     \/ /\ SlotErrors
                        /\ Finish(s, j, FALSE)
                        /\ UNCHANGED <<rows, prefPicked>>
           ELSE \/ IF prefPicked
                   THEN Skip /\ UNCHANGED <<rows, prefPicked>>
                   ELSE /\ prefPicked' = TRUE
                        /\ IF cancelled[j] \/ shutClosed
                           THEN Finish(s, j, FALSE) /\ UNCHANGED rows
                           ELSE rows' = rows \cup {<<s, j>>} /\ Skip
                \/ /\ SlotErrors
                   /\ Finish(s, j, FALSE)
                   /\ UNCHANGED <<rows, prefPicked>>
        /\ UNCHANGED <<cancelled, queueVars, epc, assembling, wake, stopVars>>

\* decodeBatch.  An empty batch is not decoded.
DecodeBatch ==
    /\ epc = "stage"
    /\ todo = {}
    /\ assembling' = FALSE
    /\ IF rows = {}
       THEN epc' = "top" /\ UNCHANGED todo
       ELSE \/ /\ epc' = "commit"
               /\ todo' = {s \in Slots : sactive[s] /\ \E r \in rows : r[1] = s}
            \/ /\ DecodeCanFail
               /\ epc' = "failed"
               /\ todo' = {s \in Slots : sactive[s]}
    /\ Skip
    /\ UNCHANGED <<cancelled, queueVars, rows, prefPicked, wake, stopVars>>

\* processBatch after a failed decode: finishSlot(s, err) for every slot.
\* finishSlot does nothing for a slot that is not active.
DecodeFailed(s) ==
    /\ epc = "failed"
    /\ s \in todo
    /\ todo' = todo \ {s}
    /\ Finish(s, sjob[s], FALSE)
    /\ UNCHANGED <<cancelled, queueVars, epc, assembling, rows, prefPicked,
                   wake, stopVars>>

\* chatJob.send for a response that is not terminal.
SendDelta(j) ==
    IF pend[j] = <<>> /\ Len(ch[j]) < ChanCap
    THEN /\ ch' = [ch EXCEPT ![j] = Append(@, "delta")]
         /\ late' = [late EXCEPT ![j] = @ \/ term[j] > 0]
         /\ UNCHANGED <<pend, term>>
    ELSE /\ pend' = [pend EXCEPT ![j] = Append(@, "delta")]
         /\ UNCHANGED <<ch, term, late>>

\* commitBatch and the sampling that follows it, one slot.  A staged row is
\* applied only if its slot is still active (DecodeBatch leaves the others
\* out of todo).  A prefill row ends prefill; a generation row yields
\* responses, then possibly the end of generation or an error.  One round
\* can send several responses and then end: a token can release several
\* stop-gate pieces and then reach max_tokens, and MTP sends every accepted
\* token of a verified prefix.  So a response may leave the slot in todo,
\* and the finish that follows can find job.pending non-empty.  A send to a
\* cancelled job fails and finishes the slot.
CommitBatch(s) ==
    LET j == sjob[s]
    IN  /\ epc = "commit"
        /\ s \in todo
        /\ IF sphase[s] = "prefill"
           THEN /\ sphase' = [sphase EXCEPT ![s] = "gen"]
                /\ todo' = todo \ {s}
                /\ UNCHANGED <<sjob, sactive, sdeliv, dfin, quar, resident, workVars,
                               chanVars, acctVars>>
           ELSE \/ /\ ~cancelled[j]
                   /\ delta[j] < MaxDeltas
                   /\ delta' = [delta EXCEPT ![j] = @ + 1]
                   /\ SendDelta(j)
                   /\ \E more \in BOOLEAN :
                          todo' = IF more THEN todo ELSE todo \ {s}
                   /\ UNCHANGED <<jpc, closes, resv, result, streams, slotVars,
                                  workVars>>
                \/ /\ todo' = todo \ {s}
                   /\ \/ Finish(s, j, TRUE)
                      \/ (cancelled[j] \/ SlotErrors) /\ Finish(s, j, FALSE)
        /\ UNCHANGED <<cancelled, queueVars, epc, assembling, rows, prefPicked, wake,
                       stopVars>>

\* The end of processBatch.
BatchDone ==
    /\ epc \in {"commit", "failed"}
    /\ todo = {}
    /\ epc' = "top"
    /\ rows' = {}
    /\ Skip
    /\ UNCHANGED <<cancelled, queueVars, todo, assembling, prefPicked, wake, stopVars>>

\* drainSlots, one slot: wait for its worker, finish it, clear its resident
\* sequence.  The engine is stopping, so finishSlot does not park.
DrainSlots(s) ==
    LET j == sjob[s]
    IN  /\ epc = "drain"
        /\ s \in todo
        /\ sdeliv[s] => worker[s] = "done"
        /\ todo' = todo \ {s}
        /\ IF sdeliv[s] /\ dfin[s] # "data"
           THEN ReleaseSlot(s, j, dfin[s] = "ok" /\ derr[s] = "none", "none")
           ELSE IF sdeliv[s] \/ sactive[s]
           THEN Finish(s, j, FALSE)
           ELSE /\ resident' = [resident EXCEPT ![s] = NoJob]
                /\ UNCHANGED <<chanVars, acctVars, sjob, sactive, sphase, sdeliv,
                               dfin, quar, workVars>>
        /\ UNCHANGED <<cancelled, queueVars, epc, assembling, rows,
                       prefPicked, wake, stopVars>>

\* drainSlots: fail every job in pendingJobs and requestQ, then processLoop
\* returns and closes loopDone.
DrainJobs ==
    /\ epc = "drain"
    /\ todo = {}
    /\ FailJobs(Range(pendingJobs) \cup Range(requestQ))
    /\ pendingJobs' = <<>>
    /\ requestQ' = <<>>
    /\ epc' = "exited"
    /\ UNCHANGED <<cancelled, slotVars, workVars, fillQ, todo, assembling,
                   rows, prefPicked, wake, stopVars>>

EngineStep ==
    \/ Loop \/ LoopWait \/ AdmitBatch \/ FillSlots \/ DecodeBatch \/ BatchDone
    \/ DrainJobs
    \/ \E s \in Slots : \/ ReleaseCanceled(s) \/ Stage(s) \/ DecodeFailed(s)
                        \/ CommitBatch(s) \/ DrainSlots(s)

-----------------------------------------------------------------------------
(* batchEngine.stop. *)

\* stopped.CompareAndSwap(false, true).
StopBegin ==
    /\ spc = "run"
    /\ stopped' = TRUE
    /\ spc' = "close"
    /\ UNCHANGED <<chanVars, acctVars, cancelled, slotVars, workVars,
                   queueVars, epc, todo, assembling, rows, prefPicked, wake,
                   admClosed, shutClosed>>

\* close(admissionCh).
StopCloseAdmission ==
    /\ spc = "close"
    /\ admClosed' = TRUE
    /\ spc' = "lock"
    /\ UNCHANGED <<chanVars, acctVars, cancelled, slotVars, workVars,
                   queueVars, epc, todo, assembling, rows, prefPicked, wake,
                   stopped, shutClosed>>

\* admissionMu.Lock, close(shutdownCh), Unlock.  The lock is granted only
\* when no caller is inside submit's select.
StopBarrier ==
    /\ spc = "lock"
    /\ \A j \in Jobs : jpc[j] # "select"
    /\ shutClosed' = TRUE
    /\ spc' = "wait"
    /\ UNCHANGED <<chanVars, acctVars, cancelled, slotVars, workVars,
                   queueVars, epc, todo, assembling, rows, prefPicked, wake,
                   stopped, admClosed>>

\* <-loopDone.
StopReturn ==
    /\ spc = "wait"
    /\ epc = "exited"
    /\ spc' = "done"
    /\ UNCHANGED <<chanVars, acctVars, cancelled, slotVars, workVars,
                   queueVars, epc, todo, assembling, rows, prefPicked, wake,
                   stopped, admClosed, shutClosed>>

StopStep == StopCloseAdmission \/ StopBarrier \/ StopReturn

-----------------------------------------------------------------------------
Next ==
    \/ EngineStep
    \/ CtxWake
    \/ StopBegin
    \/ StopStep
    \/ \E s \in Slots : Deliver(s)
    \/ \E j \in Jobs : \/ Start(j) \/ SubmitEnter(j) \/ SubmitSelect(j)
                       \/ Cancel(j) \/ Read(j)

\* Code that has started keeps running.  New requests, cancellation and the
\* start of stop are up to the environment and may never happen.
Fairness ==
    /\ WF_vars(EngineStep)
    /\ WF_vars(CtxWake)
    /\ WF_vars(StopStep)
    /\ \A s \in Slots : WF_vars(Deliver(s))
    /\ \A j \in Jobs : WF_vars(SubmitEnter(j) \/ SubmitSelect(j))
    \* 20.5.3: "A consumer that stops reading must signal cancellation so a
    \* blocked send cannot strand the operation."  A consumer that keeps this
    \* rule reads what is in its stream for as long as it has not cancelled.
    \* The consumers of the jobs in Stuck do not keep it.
    /\ \A j \in Jobs \ Stuck : WF_vars(~cancelled[j] /\ Read(j))

Spec == Init /\ [][Next]_vars /\ Fairness

-----------------------------------------------------------------------------
(* Safety.  Each of these must hold in every reachable state. *)

OnSlot(j) == {s \in Slots : sjob[s] = j}
Waiting == Len(requestQ) + Len(pendingJobs) + Len(fillQ)
Count(q, j) == Cardinality({i \in DOMAIN q : q[i] = j})

\* 20.5.4: "A generation slot owns one active job at a time."  A job is on
\* at most one slot, an active or parked slot has a job, and a slot cannot
\* be both active and parked.
SlotOwnsOneJob ==
    /\ \A j \in Jobs : Cardinality(OnSlot(j)) <= 1
    /\ \A j \in Jobs : jpc[j] = "slot" <=> OnSlot(j) # {}
    /\ \A s \in Slots : (sactive[s] \/ sdeliv[s]) => sjob[s] # NoJob
    /\ \A s \in Slots : ~(sactive[s] /\ sdeliv[s])

\* A job waits in exactly one place, once.
QueuedOnce ==
    \A j \in Jobs :
        /\ jpc[j] = "queued" <=> Count(requestQ, j) = 1
        /\ jpc[j] = "pending" <=> Count(pendingJobs, j) + Count(fillQ, j) = 1
        /\ Count(requestQ, j) + Count(pendingJobs, j) + Count(fillQ, j) <= 1

\* 20.5.4: "Preserve the mapping ... from every output row to its job."  A
\* row in the shared batch belongs to the job that owns its slot, and no two
\* jobs have rows on one sequence in one decode.
RowsMatchOwner ==
    /\ \A r \in rows : sactive[r[1]] => sjob[r[1]] = r[2]
    /\ \A r1, r2 \in rows : r1[1] = r2[1] => r1[2] = r2[2]

\* batchgen_engine.go: a slot released while a batch is assembling "must not
\* be reassigned in the same iteration".
QuarantineHolds == \A s \in Slots : quar[s] => ~sactive[s]

\* 20.5.4: "Reset request-specific parser, sampler, proposal, media,
\* cancellation and error state on reuse."  A slot without a job carries
\* nothing of the last one.
IdleSlotIsClean ==
    \A s \in Slots : sjob[s] = NoJob =>
        ~sactive[s] /\ ~sdeliv[s] /\ sphase[s] = "idle" /\ dfin[s] = "none"

\* 20.5.4: "Cancellation and errors clear the affected state without
\* disturbing other jobs."  Only a job that ended with a delivered success
\* leaves a resident sequence behind.
ResidentOnlyAfterSuccess ==
    \A s \in Slots : resident[s] # NoJob => result[resident[s]] = "ok"

\* 20.5.4: "A failed shared decode must identify all affected jobs and
\* prevent publication of partially advanced cache state."  A job with a row
\* in a failed decode has failed by the time the failure has been handled.
\* A failed job never turns into a success, and by ResidentOnlyAfterSuccess
\* it leaves no resident sequence.
FailedDecodeFailsAll ==
    (epc = "failed" /\ todo = {}) =>
        \A r \in rows : result[r[2]] \in {"err", "cancel"}

\* 20.5.3: "The producer owns completion of its output."  A stream is closed
\* at most once.
ClosedOnce == \A j \in Jobs : closes[j] <= 1

\* Nothing is sent on a closed stream (in Go that is a panic).  Every job the
\* engine or a caller still handles, and every job a worker sends for, has
\* an open stream.
NoSendAfterClose ==
    /\ \A j \in Jobs : jpc[j] # "closed" => closes[j] = 0
    /\ \A s \in Slots : worker[s] = "run" => closes[wjob[s]] = 0

\* A parked slot's worker sends for the job the slot holds, and no slot
\* is reused while a worker still runs for it.
WorkerMatchesSlot ==
    \A s \in Slots : worker[s] = "run" => sdeliv[s] /\ sjob[s] = wjob[s]

\* A stream carries at most one terminal response and nothing after it.
OneTerminal == \A j \in Jobs : term[j] <= 1 /\ ~late[j]

\* A stream that was closed carried its terminal response, unless the job
\* was cancelled or the engine was stopping.  sendErrorResponse does not
\* promise a cancelled caller its error.
TerminalBeforeClose ==
    \A j \in Jobs : (closes[j] > 0 /\ ~cancelled[j] /\ ~stopped) => term[j] = 1

\* The same without the exception for a stopping engine.  This does not
\* hold; BatchEngineKnown.cfg lists it.
TerminalBeforeCloseOnStop ==
    \A j \in Jobs : (closes[j] > 0 /\ ~cancelled[j]) => term[j] = 1

\* A job the engine counts as a success had its final response delivered.
SuccessWasDelivered == \A j \in Jobs : result[j] = "ok" => term[j] = 1

\* 20.5.3: "Release each owned permit, counter, reservation and worker
\* exactly once, including early errors."  The stream counter is the number
\* of jobs between chatStreaming and the close of their stream, so it is
\* lowered once for each, never twice and never before the job is done.
StreamsCounted ==
    streams = Cardinality({j \in Jobs : jpc[j] \notin {"new", "closed"}})

\* A closed stream holds no reservation and no pending responses.
NothingHeldAtClose ==
    \A j \in Jobs : jpc[j] = "closed" => resv[j] # "held" /\ pend[j] = <<>>

\* At quiescence nothing is held: with every started job closed there is no
\* job on a slot, no parked slot, no running worker, and nothing queued.
QuiescentHoldsNothing ==
    (\A j \in Jobs : jpc[j] \in {"new", "closed"}) =>
        /\ streams = 0
        /\ \A s \in Slots : sjob[s] = NoJob /\ worker[s] # "run"
        /\ Waiting = 0

\* batchEngine.stop: once shutdownCh is closed no caller is inside submit's
\* select, so nothing can enter requestQ behind drainSlots.
SubmitBarrier == shutClosed => \A j \in Jobs : jpc[j] # "select"

\* After the loop has returned it owns no job, no slot and no sequence.
StopLeavesNothing ==
    epc = "exited" =>
        /\ \A j \in Jobs : jpc[j] \notin {"queued", "pending", "slot"}
        /\ \A s \in Slots : sjob[s] = NoJob /\ resident[s] = NoJob
        /\ \A s \in Slots : worker[s] # "run"

\* 20.5.4: "Cancellation and errors clear the affected state without
\* disturbing other jobs."  A failed decode ends only jobs that had a row in
\* it: every slot the failure is about to finish has a row in the batch.
\* This does not hold; BatchEngineKnown.cfg lists it.
DecodeFailureSparesOthers ==
    epc = "failed" => \A s \in todo : \E r \in rows : r[1] = s

-----------------------------------------------------------------------------
(* Liveness.  Checked under Fairness. *)

\* Every slot is parked for a job in Stuck and its worker is blocked on the
\* stream.  If that lasts for ever no other job can be given a slot; the
\* consumers broke the rule of 20.5.3 and the engine is not at fault.
StuckHoldAll ==
    \A s \in Slots : sdeliv[s] /\ worker[s] = "run" /\ sjob[s] \in Stuck

\* Every submitted job ends with its stream closed, if its consumer reads or
\* cancels.  A job in Stuck that stays parked on one slot for ever does not
\* prevent this while another slot exists: a slow consumer does not block
\* the other slots.
JobTerminates ==
    \/ <>[]StuckHoldAll
    \/ \A j \in Jobs \ Stuck : jpc[j] # "new" ~> jpc[j] = "closed"

\* 20.5.3: "Propagate cancellation into waits, execution and delivery."  A
\* cancelled job ends and frees its slot, whatever any consumer does, even
\* with every slot parked.
CancelEndsJob == \A j \in Jobs : cancelled[j] ~> jpc[j] = "closed"

\* A job that waits for a slot is given one or is refused.
QueuedJobMoves ==
    \/ <>[]StuckHoldAll
    \/ \A j \in Jobs : jpc[j] \in {"select", "queued", "pending"}
                       ~> jpc[j] \in {"slot", "closed"}

\* stop returns, whatever the consumers do.
StopReturns == spc # "run" ~> spc = "done"

\* After stop the stream counter reaches zero, so Model.Unload can go on.
StreamsDrainAfterStop == spc = "done" ~> streams = 0
=============================================================================
