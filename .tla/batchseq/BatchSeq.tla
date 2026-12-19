------------------------------ MODULE BatchSeq ------------------------------
(***************************************************************************)
(* A model of the embedding and reranking runtimes of one model handle:    *)
(* the sequence-batch engine (sdk/kronk/model/batchseq_engine.go and       *)
(* batchseq_plan.go), its context-pool fallback (pool.go), their callers   *)
(* (Model.Embeddings in embed.go, Model.Rerank in rerank.go) and the part  *)
(* of Model.Unload in model.go that stops them.  Manual section 20.5.5     *)
(* states the rules, with 20.5.3 for cancellation and release; the         *)
(* invariants at the end of this file are those rules.                     *)
(*                                                                         *)
(* The decision scheduler (decision_scheduler.go) follows the same         *)
(* protocol: beginSubmit, closeAdmission, terminate, drain and jobs that   *)
(* carry over between batches.  It has no actions of its own here.  When   *)
(* it changes, check it against this model.                                *)
(*                                                                         *)
(* Each action is one step that the Go code performs without another       *)
(* goroutine being able to observe a half-way state (one mutex section,    *)
(* one atomic operation, one channel operation).  The comment on each      *)
(* action names the Go code it stands for.  When that code changes,        *)
(* change the action with it.                                              *)
(*                                                                         *)
(* An input is the pair <<request, index>>.  The row that a decode         *)
(* produces for a sequence is the input that was staged on that sequence,  *)
(* so a row that reaches the wrong request or the wrong index is visible.  *)
(*                                                                         *)
(* Three places take more than one Go statement as one step.  Each is      *)
(* safe for the reason given:                                              *)
(*   - A loop of the engine goroutine over several jobs that reads each    *)
(*     job's context once, or completes each job once, is one step.  The   *)
(*     jobs are independent and a context only ever goes from live to      *)
(*     cancelled.                                                          *)
(*   - Work that only the engine goroutine can see (building the schedule) *)
(*     is part of the step that precedes it.                               *)
(*   - job.complete is a sync.Once around a send on a channel with room    *)
(*     for one value.  It is modelled as "the first completion wins" and   *)
(*     never blocks, whether or not the caller still waits.                *)
(*                                                                         *)
(* Left out on purpose: tokens, pooling and normalization; output widths   *)
(* (requests of different widths never share a decode); an input that the  *)
(* scheduler rejects (no tokens, or more than the batch holds); the exact  *)
(* point where the token limit ends a batch (with TokenLimitSplits a batch *)
(* may end after any number of inputs, taken in the scheduler's            *)
(* round-robin order); wall-clock time (the unload timeout is an action    *)
(* that may happen whenever it is armed); the Kronk-level permit, which    *)
(* Admission.tla covers; and model load.  A request identity is used once. *)
(*                                                                         *)
(* "They do not consume generation slots" is a fact about structure, not   *)
(* about interleaving: Model init picks exactly one of the generation      *)
(* engine, the sequence-batch engine or the context pool (model.go), so a  *)
(* handle modelled here has no generation slots at all.  Nothing below     *)
(* checks it.                                                              *)
(*                                                                         *)
(* Run:  the command is at the top of BatchSeq.cfg and BatchSeqLive.cfg    *)
(***************************************************************************)
EXTENDS Integers, Sequences, FiniteSets

CONSTANTS
    Requests,          \* concurrent callers of Embeddings or Rerank
    MaxItems,          \* a request has 1..MaxItems inputs
    MaxSeq,            \* batchSeqEngine.maxSeq: sequences in one decode
    QueueDepth,        \* cap(batchSeqEngine.requestQ)
    Contexts,          \* the contexts of the fallback pool
    Runtimes,          \* which runtimes to check: "batchseq", "pool"
    DecodeFailures,    \* how a decode may fail: "fatal", "retryable", or not at all
    TokenLimitSplits,  \* TRUE: the token limit may end a batch before MaxSeq inputs
    MaxCancels,        \* how many callers' contexts may end in one run
    UnloadCanTimeOut,  \* TRUE: the context given to Model.Unload may end while it waits
    NoCtx,
    NoRow

ASSUME /\ MaxItems \in Nat \ {0}
       /\ MaxSeq \in Nat \ {0}
       /\ QueueDepth \in Nat \ {0}
       /\ Runtimes \subseteq {"batchseq", "pool"} /\ Runtimes # {}
       \* evaluateSchedule reports every failure as fatal.  "retryable" is the
       \* other branch of processLoop.  For embedding and rerank only a test
       \* evaluator reaches it.  The decision engine reaches it in production
       \* (decision_engine.go: a decode code above 0 followed by a clean clear).
       /\ DecodeFailures \subseteq {"fatal", "retryable"}
       /\ MaxCancels \in Nat
       /\ TokenLimitSplits \in BOOLEAN
       /\ UnloadCanTimeOut \in BOOLEAN
       /\ NoCtx \notin Contexts

VARIABLES
    runtime,     \* which runtime Model init chose (m.batchSeq or m.pool)
    len,         \* len[r]: number of inputs of request r
    pc,          \* pc[r]: where request r is
    cancelled,   \* cancelled[r]: r's context is done
    outcome,     \* outcome[r]: what r's call returned
    rows,        \* rows[r]: the rows r's call returned
    streams,     \* Model.activeStreams
    unloaded,    \* Model.unloaded
    upc,         \* where Model.Unload is
    batchFreed,  \* batchSeqEngine.batchFreed
    ctxFreed,    \* the native context (or every pool context) is freed
    \* The sequence-batch engine.
    stopped,     \* batchSeqEngine.stopped
    accepting,   \* batchSeqEngine.accepting; admissionCh is closed when FALSE
    shutClosed,  \* shutdownCh is closed
    engErr,      \* batchSeqEngine.err
    submitters,  \* batchSeqEngine.submitWG
    queue,       \* batchSeqEngine.requestQ
    epc,         \* where processLoop is; "exited" also means doneCh is closed
    active,      \* processLoop's active jobs, in scheduling order
    entries,     \* schedule.entries: entry i is staged on sequence i
    termErr,     \* the error processLoop passes to terminate
    next,        \* next[r]: job.next (in the pool, the input being worked on)
    outs,        \* outs[r]: job.outputs (in the pool, the rows built so far)
    res,         \* res[r]: what job.complete put into resultCh
    \* The context pool.
    avail,       \* contextPool.avail
    held,        \* held[r]: the context r acquired
    kv           \* kv[c]: the input last decoded on context c

cfgVars    == <<runtime, len>>
unloadVars == <<unloaded, upc, batchFreed, ctxFreed>>
admVars    == <<stopped, accepting, shutClosed, engErr>>
loopVars   == <<epc, active, entries, termErr>>
jobVars    == <<next, outs, res>>
poolVars   == <<avail, held, kv>>
callVars   == <<pc, cancelled, outcome, rows>>

vars == <<cfgVars, callVars, streams, unloadVars, admVars, submitters, queue,
          loopVars, jobVars, poolVars>>

Inputs == Requests \X (1..MaxItems)

Range(s) == {s[i] : i \in 1..Len(s)}

\* The requests that have an input in the current schedule
\* (batchSeqScheduleJobs).
EntryJobs == {e[1] : e \in Range(entries)}

\* Results a job can be completed with, and outcomes a call can return.
\*   "decode"      the shared decode this request took part in failed
\*   "collateral"  a decode this request took no part in failed
\*   "unloading"   beginActiveOperation refused the call
Results  == {"ok", "cancel", "stopped", "decode", "collateral"}
Outcomes == Results \cup {"unloading"}

\* batchSeqEngine.stoppedErr: the stored error, else errBatchSeqStopped.
StopCause == IF engErr = "decode" THEN "decode" ELSE "stopped"

\* What a request that took no part in the failing step is told.
Told(cause) == IF cause = "decode" THEN "collateral" ELSE "stopped"

NoResults == [r \in Requests |-> "none"]

\* job.complete for every request r with want[r] # "none".  sync.Once: only
\* the first completion of a job has any effect.
Complete(want) ==
    res' = [r \in Requests |-> IF res[r] = "none" THEN want[r] ELSE res[r]]

All(S, result) == [r \in Requests |-> IF r \in S THEN result ELSE "none"]

NotCancelled(r) == ~cancelled[r]

RECURSIVE Left(_)
\* Inputs not yet scheduled, over a sequence of jobs.
Left(s) == IF s = <<>> THEN 0 ELSE (len[Head(s)] - next[Head(s)]) + Left(Tail(s))

RECURSIVE RoundRobin(_, _, _, _)
\* scheduleBatchSeq: take n inputs, one per job in turn.  A job with inputs
\* left goes to the back of the line; a job with none leaves it.
RoundRobin(pending, nx, ents, n) ==
    IF n = 0 \/ pending = <<>>
    THEN [entries |-> ents, remaining |-> pending, next |-> nx]
    ELSE LET j   == Head(pending)
             nx2 == [nx EXCEPT ![j] = @ + 1]
             e2  == Append(ents, <<j, nx2[j]>>)
         IN  IF nx2[j] = len[j]
             THEN RoundRobin(Tail(pending), nx2, e2, n - 1)
             ELSE RoundRobin(Append(Tail(pending), j), nx2, e2, n - 1)

Min(a, b) == IF a < b THEN a ELSE b

TypeOK ==
    /\ runtime \in Runtimes
    /\ len \in [Requests -> 1..MaxItems]
    /\ pc \in [Requests -> {"idle", "opAdd", "opChk", "submit", "enqueue",
                            "enqOk", "enqErr", "wait", "acquire", "decode",
                            "read", "release", "end", "done"}]
    /\ cancelled \in [Requests -> BOOLEAN]
    /\ outcome \in [Requests -> Outcomes \cup {"none"}]
    /\ rows \in [Requests -> [1..MaxItems -> Inputs \cup {NoRow}]]
    /\ streams \in Nat
    /\ unloaded \in BOOLEAN
    /\ upc \in {"idle", "stop", "closeAdm", "closeShut", "wg", "streams",
                "free", "failed", "done"}
    /\ batchFreed \in BOOLEAN
    /\ ctxFreed \in BOOLEAN
    /\ stopped \in BOOLEAN
    /\ accepting \in BOOLEAN
    /\ shutClosed \in BOOLEAN
    /\ engErr \in {"none", "stopped", "decode"}
    /\ submitters \in Nat
    /\ queue \in Seq(Requests) /\ Len(queue) <= QueueDepth
    /\ epc \in {"off", "top", "recv", "recvChk", "collect", "schedule", "chk",
                "eval", "store", "finish", "term", "termWait", "exited"}
    /\ active \in Seq(Requests)
    /\ entries \in Seq(Inputs)
    /\ termErr \in {"stopped", "decode"}
    /\ next \in [Requests -> 0..MaxItems]
    /\ outs \in [Requests -> [1..MaxItems -> Inputs \cup {NoRow}]]
    /\ res \in [Requests -> Results \cup {"none"}]
    /\ avail \subseteq Contexts
    /\ held \in [Requests -> Contexts \cup {NoCtx}]
    /\ kv \in [Contexts -> Inputs \cup {NoRow}]

Init ==
    /\ runtime \in Runtimes
    /\ len \in [Requests -> 1..MaxItems]
    /\ pc = [r \in Requests |-> "idle"]
    /\ cancelled = [r \in Requests |-> FALSE]
    /\ outcome = [r \in Requests |-> "none"]
    /\ rows = [r \in Requests |-> [k \in 1..MaxItems |-> NoRow]]
    /\ streams = 0
    /\ unloaded = FALSE
    /\ upc = "idle"
    /\ batchFreed = FALSE
    /\ ctxFreed = FALSE
    /\ stopped = FALSE
    /\ accepting = TRUE
    /\ shutClosed = FALSE
    /\ engErr = "none"
    /\ submitters = 0
    /\ queue = <<>>
    /\ epc = IF runtime = "batchseq" THEN "top" ELSE "off"
    /\ active = <<>>
    /\ entries = <<>>
    /\ termErr = "stopped"
    /\ next = [r \in Requests |-> 0]
    /\ outs = [r \in Requests |-> [k \in 1..MaxItems |-> NoRow]]
    /\ res = NoResults
    /\ avail = IF runtime = "pool" THEN Contexts ELSE {}
    /\ held = [r \in Requests |-> NoCtx]
    /\ kv = [c \in Contexts |-> NoRow]

-----------------------------------------------------------------------------
(* The caller: Model.Embeddings and Model.Rerank. *)

\* The call returns result before it reached the wait for its job.
Return(r, result, at) ==
    /\ outcome' = [outcome EXCEPT ![r] = result]
    /\ pc' = [pc EXCEPT ![r] = at]

\* beginActiveOperation, first look at Model.unloaded.
Start(r) ==
    /\ pc[r] = "idle"
    /\ IF unloaded THEN Return(r, "unloading", "done")
       ELSE pc' = [pc EXCEPT ![r] = "opAdd"] /\ UNCHANGED outcome
    /\ UNCHANGED <<cfgVars, cancelled, rows, streams, unloadVars, admVars,
                   submitters, queue, loopVars, jobVars, poolVars>>

\* beginActiveOperation: activeStreams.Add(1).
OpAdd(r) ==
    /\ pc[r] = "opAdd"
    /\ streams' = streams + 1
    /\ pc' = [pc EXCEPT ![r] = "opChk"]
    /\ UNCHANGED <<cfgVars, cancelled, outcome, rows, unloadVars, admVars,
                   submitters, queue, loopVars, jobVars, poolVars>>

\* beginActiveOperation, second look at Model.unloaded; then the choice of
\* runtime (m.batchSeq != nil).  On the sequence-batch path this is also
\* the look at ctx.Err() in processEmbeddingsBatchSeq, processRerankBatchSeq
\* and at the top of batchSeqEngine.run: the job does not exist yet, so
\* nobody else reads this context.
OpChk(r) ==
    /\ pc[r] = "opChk"
    /\ IF unloaded
       THEN /\ streams' = streams - 1
            /\ Return(r, "unloading", "done")
       ELSE /\ UNCHANGED streams
            /\ IF runtime = "pool"
               THEN pc' = [pc EXCEPT ![r] = "acquire"] /\ UNCHANGED outcome
               ELSE IF cancelled[r] THEN Return(r, "cancel", "end")
               ELSE pc' = [pc EXCEPT ![r] = "submit"] /\ UNCHANGED outcome
    /\ UNCHANGED <<cfgVars, cancelled, rows, unloadVars, admVars, submitters,
                   queue, loopVars, jobVars, poolVars>>

\* beginSubmit: one section of submitMu.
Submit(r) ==
    /\ pc[r] = "submit"
    /\ IF accepting
       THEN /\ submitters' = submitters + 1
            /\ pc' = [pc EXCEPT ![r] = "enqueue"]
            /\ UNCHANGED outcome
       ELSE /\ Return(r, Told(StopCause), "end")
            /\ UNCHANGED submitters
    /\ UNCHANGED <<cfgVars, cancelled, rows, streams, unloadVars, admVars,
                   queue, loopVars, jobVars, poolVars>>

\* enqueue: the select over requestQ, ctx.Done and admissionCh.
Enqueue(r) ==
    /\ pc[r] = "enqueue"
    /\ \/ /\ Len(queue) < QueueDepth
          /\ queue' = Append(queue, r)
          /\ pc' = [pc EXCEPT ![r] = "enqOk"]
          /\ UNCHANGED outcome
       \/ /\ cancelled[r]
          /\ Return(r, "cancel", "enqErr")
          /\ UNCHANGED queue
       \/ /\ ~accepting
          /\ Return(r, Told(StopCause), "enqErr")
          /\ UNCHANGED queue
    /\ UNCHANGED <<cfgVars, cancelled, rows, streams, unloadVars, admVars,
                   submitters, loopVars, jobVars, poolVars>>

\* enqueue: the deferred submitWG.Done.
EnqueueDone(r) ==
    /\ pc[r] \in {"enqOk", "enqErr"}
    /\ submitters' = submitters - 1
    /\ pc' = [pc EXCEPT ![r] = IF pc[r] = "enqOk" THEN "wait" ELSE "end"]
    /\ UNCHANGED <<cfgVars, cancelled, outcome, rows, streams, unloadVars,
                   admVars, queue, loopVars, jobVars, poolVars>>

\* run: the select over job.resultCh, ctx.Done and doneCh.  A cancelled
\* caller leaves; whatever the engine sends later stays in the channel.
Wait(r) ==
    /\ pc[r] = "wait"
    /\ \/ /\ res[r] # "none"
          /\ outcome' = [outcome EXCEPT ![r] = res[r]]
          /\ rows' = [rows EXCEPT ![r] = IF res[r] = "ok" THEN outs[r] ELSE @]
       \/ /\ cancelled[r]
          /\ outcome' = [outcome EXCEPT ![r] = "cancel"]
          /\ UNCHANGED rows
       \/ /\ epc = "exited"
          /\ res[r] = "none"                 \* the default branch after doneCh
          /\ outcome' = [outcome EXCEPT ![r] = Told(StopCause)]
          /\ UNCHANGED rows
    /\ pc' = [pc EXCEPT ![r] = "end"]
    /\ UNCHANGED <<cfgVars, cancelled, streams, unloadVars, admVars,
                   submitters, queue, loopVars, jobVars, poolVars>>

\* contextPool.acquire: the select over avail and ctx.Done.
Acquire(r) ==
    /\ pc[r] = "acquire"
    /\ \/ \E c \in avail :
            /\ avail' = avail \ {c}
            /\ held' = [held EXCEPT ![r] = c]
            /\ next' = [next EXCEPT ![r] = 1]
            /\ pc' = [pc EXCEPT ![r] = "decode"]
            /\ UNCHANGED outcome
       \/ /\ cancelled[r]
          /\ Return(r, "cancel", "end")
          /\ UNCHANGED <<avail, held, next>>
    /\ UNCHANGED <<cfgVars, cancelled, rows, streams, unloadVars, admVars,
                   submitters, queue, loopVars, outs, res, kv>>

\* processEmbeddings / processRerank, one input: the look at ctx.Done, then
\* the decode on the caller's own context.
PoolDecode(r) ==
    /\ pc[r] = "decode"
    /\ IF cancelled[r]
       THEN Return(r, "cancel", "release") /\ UNCHANGED kv
       ELSE \/ /\ kv' = [kv EXCEPT ![held[r]] = <<r, next[r]>>]
               /\ pc' = [pc EXCEPT ![r] = "read"]
               /\ UNCHANGED outcome
            \/ /\ DecodeFailures # {}
               /\ Return(r, "decode", "release")
               /\ UNCHANGED kv
    /\ UNCHANGED <<cfgVars, cancelled, rows, streams, unloadVars, admVars,
                   submitters, queue, loopVars, jobVars, avail, held>>

\* processEmbeddings / processRerank: GetEmbeddingsSeq reads the row back
\* from the caller's context; after the last input the rows are returned.
PoolRead(r) ==
    LET got == [outs[r] EXCEPT ![next[r]] = kv[held[r]]]
    IN  /\ pc[r] = "read"
        /\ outs' = [outs EXCEPT ![r] = got]
        /\ IF next[r] = len[r]
           THEN /\ Return(r, "ok", "release")
                /\ rows' = [rows EXCEPT ![r] = got]
                /\ UNCHANGED next
           ELSE /\ next' = [next EXCEPT ![r] = @ + 1]
                /\ pc' = [pc EXCEPT ![r] = "decode"]
                /\ UNCHANGED <<outcome, rows>>
        /\ UNCHANGED <<cfgVars, cancelled, streams, unloadVars, admVars,
                       submitters, queue, loopVars, res, poolVars>>

\* The deferred contextPool.release.
Release(r) ==
    /\ pc[r] = "release"
    /\ avail' = avail \cup {held[r]}
    /\ held' = [held EXCEPT ![r] = NoCtx]
    /\ pc' = [pc EXCEPT ![r] = "end"]
    /\ UNCHANGED <<cfgVars, cancelled, outcome, rows, streams, unloadVars,
                   admVars, submitters, queue, loopVars, jobVars, kv>>

\* The deferred endActiveOperation.
End(r) ==
    /\ pc[r] = "end"
    /\ streams' = streams - 1
    /\ pc' = [pc EXCEPT ![r] = "done"]
    /\ UNCHANGED <<cfgVars, cancelled, outcome, rows, unloadVars, admVars,
                   submitters, queue, loopVars, jobVars, poolVars>>

\* The caller's context ends: cancellation or a deadline, at any moment of
\* the call.  (A context that is done before the call behaves like one that
\* ends before the first look at it.)
Cancel(r) ==
    /\ pc[r] \notin {"idle", "done"}
    /\ ~cancelled[r]
    /\ Cardinality({x \in Requests : cancelled[x]}) < MaxCancels
    /\ cancelled' = [cancelled EXCEPT ![r] = TRUE]
    /\ UNCHANGED <<cfgVars, pc, outcome, rows, streams, unloadVars, admVars,
                   submitters, queue, loopVars, jobVars, poolVars>>

-----------------------------------------------------------------------------
(* The engine goroutine: batchSeqEngine.processLoop. *)

\* The top of the loop: stopped.Load().  When stopped: complete the active
\* jobs, drain the queue, go to terminate.
LoopTop ==
    /\ epc = "top"
    /\ IF stopped
       THEN /\ Complete(All(Range(active) \cup Range(queue), Told(StopCause)))
            /\ active' = <<>>
            /\ queue' = <<>>
            /\ termErr' = StopCause
            /\ epc' = "term"
       ELSE /\ epc' = IF active = <<>> THEN "recv" ELSE "collect"
            /\ UNCHANGED <<active, queue, termErr, res>>
    /\ UNCHANGED <<cfgVars, callVars, streams, unloadVars, admVars, submitters,
                   entries, next, outs, poolVars>>

\* The select over shutdownCh and requestQ, taken with nothing active.
Receive ==
    /\ epc = "recv"
    /\ \/ /\ shutClosed
          /\ Complete(All(Range(queue), Told(StopCause)))      \* drain
          /\ queue' = <<>>
          /\ termErr' = StopCause
          /\ epc' = "term"
          /\ UNCHANGED active
       \/ /\ queue # <<>>
          /\ active' = <<Head(queue)>>
          /\ queue' = Tail(queue)
          /\ epc' = "recvChk"
          /\ UNCHANGED <<termErr, res>>
    /\ UNCHANGED <<cfgVars, callVars, streams, unloadVars, admVars, submitters,
                   entries, next, outs, poolVars>>

\* stopped.Load() after a job was received.
ReceiveCheck ==
    /\ epc = "recvChk"
    /\ IF stopped
       THEN /\ Complete(All(Range(active), Told(StopCause)))
            /\ active' = <<>>
            /\ termErr' = StopCause
            /\ epc' = "term"
       ELSE /\ epc' = "collect"
            /\ UNCHANGED <<active, termErr, res>>
    /\ UNCHANGED <<cfgVars, callVars, streams, unloadVars, admVars, submitters,
                   queue, entries, next, outs, poolVars>>

\* collectBatchSeqJobs: take what the queue holds now.  The engine is the
\* only receiver, so the snapshot and the receives are one step.
Collect ==
    /\ epc = "collect"
    /\ active' = active \o queue
    /\ queue' = <<>>
    /\ epc' = "schedule"
    /\ UNCHANGED <<cfgVars, callVars, streams, unloadVars, admVars, submitters,
                   entries, termErr, jobVars, poolVars>>

\* completeCanceledBatchSeqJobs, then scheduleBatchSeq.  The schedule holds
\* at most MaxSeq inputs; the token limit may end it sooner.
Schedule ==
    LET alive == SelectSeq(active, NotCancelled)
        gone  == Range(active) \ Range(alive)
        most  == Min(MaxSeq, Left(alive))
    IN  /\ epc = "schedule"
        /\ Complete(All(gone, "cancel"))
        /\ IF alive = <<>>
           THEN /\ active' = <<>>
                /\ epc' = "top"
                /\ UNCHANGED <<entries, next>>
           ELSE \E n \in (IF TokenLimitSplits THEN 1..most ELSE {most}) :
                  LET s == RoundRobin(alive, next, <<>>, n)
                  IN  /\ entries' = s.entries
                      /\ active' = s.remaining
                      /\ next' = s.next
                      /\ epc' = "chk"
        /\ UNCHANGED <<cfgVars, callVars, streams, unloadVars, admVars,
                       submitters, queue, termErr, outs, poolVars>>

\* stopped.Load() before the decode.
PreDecodeCheck ==
    /\ epc = "chk"
    /\ IF stopped
       THEN /\ Complete(All(EntryJobs \cup Range(active) \cup Range(queue),
                            Told(StopCause)))
            /\ entries' = <<>>
            /\ active' = <<>>
            /\ queue' = <<>>
            /\ termErr' = StopCause
            /\ epc' = "term"
       ELSE /\ epc' = "eval"
            /\ UNCHANGED <<entries, active, queue, termErr, res>>
    /\ UNCHANGED <<cfgVars, callVars, streams, unloadVars, admVars, submitters,
                   next, outs, poolVars>>

\* e.evaluate(schedule): the shared decode returns.  On success the row of
\* sequence i is the input staged on sequence i, which is entries[i].
\* A failure completes the jobs in the schedule; a fatal one also completes
\* the rest of the active jobs and ends the loop.
Evaluate ==
    /\ epc = "eval"
    /\ \/ /\ epc' = "store"
          /\ UNCHANGED <<active, entries, termErr, res>>
       \/ /\ "retryable" \in DecodeFailures
          /\ Complete(All(EntryJobs, "decode"))
          /\ active' = SelectSeq(active, LAMBDA j : j \notin EntryJobs)
          /\ entries' = <<>>
          /\ epc' = "top"
          /\ UNCHANGED termErr
       \/ /\ "fatal" \in DecodeFailures
          /\ Complete([r \in Requests |->
                         IF r \in EntryJobs THEN "decode"
                         ELSE IF r \in Range(active) THEN "collateral"
                         ELSE "none"])
          /\ active' = <<>>
          /\ entries' = <<>>
          /\ termErr' = "decode"
          /\ epc' = "term"
    /\ UNCHANGED <<cfgVars, callVars, streams, unloadVars, admVars, submitters,
                   queue, next, outs, poolVars>>

\* The loop that copies outputs[i] to entry.job.outputs[entry.itemOffset]
\* unless that job's context is done.
Store ==
    /\ epc = "store"
    /\ outs' = [r \in Requests |-> [k \in 1..MaxItems |->
                  IF ~cancelled[r] /\ \E i \in 1..Len(entries) : entries[i] = <<r, k>>
                  THEN entries[CHOOSE i \in 1..Len(entries) : entries[i] = <<r, k>>]
                  ELSE outs[r][k]]]
    /\ epc' = "finish"
    /\ UNCHANGED <<cfgVars, callVars, streams, unloadVars, admVars, submitters,
                   queue, active, entries, termErr, next, res, poolVars>>

\* The loop over schedule.done, then completeCanceledBatchSeqJobs.
Finish ==
    LET finished == {j \in EntryJobs : next[j] = len[j]}
    IN  /\ epc = "finish"
        /\ Complete([r \in Requests |->
                       IF r \in finished THEN (IF cancelled[r] THEN "cancel" ELSE "ok")
                       ELSE IF r \in Range(active) /\ cancelled[r] THEN "cancel"
                       ELSE "none"])
        /\ active' = SelectSeq(active, NotCancelled)
        /\ entries' = <<>>
        /\ epc' = "top"
        /\ UNCHANGED <<cfgVars, callVars, streams, unloadVars, admVars,
                       submitters, queue, termErr, next, outs, poolVars>>

\* closeAdmission: one section of submitMu.  Only the first call has an
\* effect; the engine and stop may both call it.
CloseAdmission(cause) ==
    IF accepting
    THEN accepting' = FALSE /\ engErr' = cause
    ELSE UNCHANGED <<accepting, engErr>>

\* terminate: closeAdmission.
Terminate ==
    /\ epc = "term"
    /\ CloseAdmission(termErr)
    /\ epc' = "termWait"
    /\ UNCHANGED <<cfgVars, callVars, streams, unloadVars, stopped, shutClosed,
                   submitters, queue, active, entries, termErr, jobVars, poolVars>>

\* terminate: submitWG.Wait returns, the last drain, then the deferred
\* close(doneCh) and wg.Done.  With admission closed and no submitter left
\* nothing can reach the queue between these, so they are one step.
Exit ==
    /\ epc = "termWait"
    /\ submitters = 0
    /\ Complete(All(Range(queue), Told(termErr)))
    /\ queue' = <<>>
    /\ epc' = "exited"
    /\ UNCHANGED <<cfgVars, callVars, streams, unloadVars, admVars, submitters,
                   active, entries, termErr, next, outs, poolVars>>

-----------------------------------------------------------------------------
(* Model.Unload, as far as these runtimes are concerned. *)

\* unloaded.CompareAndSwap(false, true).  A failed Unload may be tried again.
UnloadMark ==
    /\ upc \in {"idle", "failed"}
    /\ ~unloaded
    /\ unloaded' = TRUE
    /\ upc' = IF runtime = "batchseq" THEN "stop" ELSE "streams"
    /\ UNCHANGED <<cfgVars, callVars, streams, batchFreed, ctxFreed, admVars,
                   submitters, queue, loopVars, jobVars, poolVars>>

\* batchSeqEngine.stop: stopped.CompareAndSwap(false, true).
StopFlag ==
    /\ upc = "stop"
    /\ stopped' = TRUE
    /\ upc' = IF stopped THEN "wg" ELSE "closeAdm"
    /\ UNCHANGED <<cfgVars, callVars, streams, unloaded, batchFreed, ctxFreed,
                   accepting, shutClosed, engErr, submitters, queue, loopVars,
                   jobVars, poolVars>>

\* batchSeqEngine.stop: closeAdmission(errBatchSeqStopped).
StopCloseAdmission ==
    /\ upc = "closeAdm"
    /\ CloseAdmission("stopped")
    /\ upc' = "closeShut"
    /\ UNCHANGED <<cfgVars, callVars, streams, unloaded, batchFreed, ctxFreed,
                   stopped, shutClosed, submitters, queue, loopVars, jobVars,
                   poolVars>>

\* batchSeqEngine.stop: close(shutdownCh).
StopCloseShutdown ==
    /\ upc = "closeShut"
    /\ shutClosed' = TRUE
    /\ upc' = "wg"
    /\ UNCHANGED <<cfgVars, callVars, streams, unloaded, batchFreed, ctxFreed,
                   stopped, accepting, engErr, submitters, queue, loopVars,
                   jobVars, poolVars>>

\* batchSeqEngine.stop: wg.Wait returns, then freeBatch.
StopWait ==
    /\ upc = "wg"
    /\ epc = "exited"
    /\ batchFreed' = TRUE
    /\ upc' = "streams"
    /\ UNCHANGED <<cfgVars, callVars, streams, unloaded, ctxFreed, admVars,
                   submitters, queue, loopVars, jobVars, poolVars>>

\* The loop over activeStreams.Load() sees zero.
StreamsDrained ==
    /\ upc = "streams"
    /\ streams = 0
    /\ upc' = "free"
    /\ UNCHANGED <<cfgVars, callVars, streams, unloaded, batchFreed, ctxFreed,
                   admVars, submitters, queue, loopVars, jobVars, poolVars>>

\* The same loop sees ctx.Done first: unloaded.Store(false), return the error.
UnloadTimeout ==
    /\ UnloadCanTimeOut
    /\ upc = "streams"
    /\ streams > 0
    /\ unloaded' = FALSE
    /\ upc' = "failed"
    /\ UNCHANGED <<cfgVars, callVars, streams, batchFreed, ctxFreed, admVars,
                   submitters, queue, loopVars, jobVars, poolVars>>

\* contextPool.close (closes avail, frees every context) or
\* freeBatchSeqContext.
UnloadFree ==
    /\ upc = "free"
    /\ ctxFreed' = TRUE
    /\ avail' = {}
    /\ upc' = "done"
    /\ UNCHANGED <<cfgVars, callVars, streams, unloaded, batchFreed, admVars,
                   submitters, queue, loopVars, jobVars, held, kv>>

-----------------------------------------------------------------------------
CallStep(r) ==
    \/ OpAdd(r) \/ OpChk(r) \/ Submit(r) \/ Enqueue(r)
    \/ EnqueueDone(r) \/ Wait(r) \/ Acquire(r) \/ PoolDecode(r) \/ PoolRead(r)
    \/ Release(r) \/ End(r)

EngineStep ==
    \/ LoopTop \/ Receive \/ ReceiveCheck \/ Collect \/ Schedule
    \/ PreDecodeCheck \/ Evaluate \/ Store \/ Finish \/ Terminate \/ Exit

UnloadStep ==
    \/ StopFlag \/ StopCloseAdmission \/ StopCloseShutdown \/ StopWait
    \/ StreamsDrained \/ UnloadFree

Next ==
    \/ \E r \in Requests : Start(r) \/ CallStep(r) \/ Cancel(r)
    \/ EngineStep
    \/ UnloadMark \/ UnloadStep \/ UnloadTimeout

\* Code that has started keeps running.  New requests, cancellation, the
\* start of an unload and its timeout are up to the environment and may
\* never happen.
Fairness ==
    /\ \A r \in Requests : WF_vars(CallStep(r))
    \* This includes the native decode: a decode that has started returns.
    /\ WF_vars(EngineStep)
    /\ WF_vars(UnloadStep)

Spec == Init /\ [][Next]_vars /\ Fairness

-----------------------------------------------------------------------------
(* Safety.  Each of these must hold in every reachable state. *)

Expected(r) == [k \in 1..MaxItems |-> IF k <= len[r] THEN <<r, k>> ELSE NoRow]

Counted == {"opChk", "submit", "enqueue", "enqOk", "enqErr", "wait",
             "acquire", "decode", "read", "release", "end"}

Holders == {r \in Requests : held[r] # NoCtx}

\* 20.5.5: "Embedding and reranking process complete inputs or
\* query-document pairs on separate sequences."  Entry i is staged on
\* sequence i, so a decode never needs a sequence the context does not have.
SeqWithinCapacity == Len(entries) <= MaxSeq

\* Same sentence: no input sits on two sequences of one decode, so no two
\* sequences produce a row for the same place.
OneSequencePerInput ==
    \A i, j \in 1..Len(entries) : i # j => entries[i] # entries[j]

\* 20.5.4: "Preserve the mapping ... from every output row to its job."
\* A row is only ever stored at the request and index it was computed for,
\* cancelled participants included: their rows reach nobody else.
RowsStayHome ==
    \A r \in Requests : \A k \in 1..MaxItems : outs[r][k] \in {NoRow, <<r, k>>}

\* 20.5.5: "Keep result order ... independent of batching."  A call that
\* succeeds returns exactly its own rows, one per input, in input order,
\* however its inputs were split over decodes or mixed with other requests.
ResultsInOrder ==
    \A r \in Requests : outcome[r] = "ok" => rows[r] = Expected(r)

\* The engine never reports success for a job with a row missing.
OkMeansComplete ==
    \A r \in Requests : res[r] = "ok" => outs[r] = Expected(r)

\* 20.5.5: "including cancellation of one participant."  A request fails
\* only for a reason of its own: its context ended, the engine was told to
\* stop, or the model is unloading.  Another participant's cancellation is
\* not on the list.  ("decode" and "collateral" are DecodeFailureIsolated.)
OutcomeJustified ==
    \A r \in Requests :
        /\ outcome[r] = "cancel" => cancelled[r]
        /\ res[r] = "cancel" => cancelled[r]
        /\ outcome[r] = "stopped" => stopped \/ ~accepting
        /\ outcome[r] = "unloading" => upc # "idle"

\* A failed shared decode fails exactly the participants in that decode.
\* evaluateSchedule reports every failure as fatal, and a fatal failure
\* ends the engine: the rest of the backlog, the queue and every later
\* request get the same error.  BatchSeqKnown.cfg lists it.
DecodeFailureIsolated ==
    \A r \in Requests : outcome[r] # "collateral" /\ res[r] # "collateral"

\* A job that a caller waits for is somewhere the engine will look: no job
\* is dropped without an answer.
NoLostJob ==
    \A r \in Requests :
        pc[r] = "wait" /\ res[r] = "none" =>
            r \in Range(queue) \cup Range(active) \cup EntryJobs

\* When the engine goroutine is gone, nothing is queued or active and every
\* enqueued job has its answer.  The default branch after doneCh in run is
\* never needed.
ExitAnswersAll ==
    epc = "exited" =>
        /\ queue = <<>> /\ active = <<>> /\ entries = <<>>
        /\ \A r \in Requests : pc[r] \in {"enqOk", "wait"} => res[r] # "none"

\* 20.5.3: "Release each owned permit, counter, reservation and worker
\* exactly once, including early errors."  The admission count of the
\* engine is the number of callers between beginSubmit and the end of
\* enqueue.
SubmittersMatch ==
    submitters = Cardinality({r \in Requests : pc[r] \in {"enqueue", "enqOk", "enqErr"}})

\* Same sentence, for Model.activeStreams.
StreamsMatch ==
    streams = Cardinality({r \in Requests : pc[r] \in Counted})

\* Same sentence, for the pool: a context is with exactly one caller or in
\* the pool, never both and never with two callers.
PoolExclusive ==
    /\ \A r1, r2 \in Requests : r1 # r2 /\ held[r1] # NoCtx => held[r1] # held[r2]
    /\ avail \cap {held[r] : r \in Holders} = {}
    /\ Holders = {r \in Requests : pc[r] \in {"decode", "read", "release"}}
    /\ runtime = "pool" /\ ~ctxFreed =>
           avail \cup {held[r] : r \in Holders} = Contexts

\* With no call in progress and the engine gone or waiting on an empty
\* queue, nothing is held.  (A caller that was cancelled can leave its job
\* in the queue; the engine is not at rest until it has taken it.)
QuiescentClean ==
    (/\ \A r \in Requests : pc[r] \in {"idle", "done"}
     /\ epc \in {"off", "exited"} \/ (epc = "recv" /\ queue = <<>>))
    => /\ streams = 0
       /\ submitters = 0
       /\ queue = <<>> /\ active = <<>> /\ entries = <<>>
       /\ Holders = {}
       /\ runtime = "pool" /\ ~ctxFreed => avail = Contexts

\* 20.5.3: "Track active use across the operation so eviction cannot
\* destroy a context that is still in use."  The reusable batch and the
\* native context are freed only after the engine goroutine is gone, and
\* the pool is closed only when no caller holds or waits for a context
\* (a release after close would send on a closed channel).
NoUseAfterFree ==
    /\ batchFreed /\ runtime = "batchseq" => epc = "exited"
    /\ ctxFreed /\ runtime = "batchseq" => epc = "exited" /\ batchFreed
    /\ ctxFreed => \A r \in Requests :
                      pc[r] \notin {"acquire", "decode", "read", "release"}

\* A finished Unload leaves no call past beginActiveOperation.
UnloadMeansIdle ==
    upc = "done" => \A r \in Requests : pc[r] \in {"idle", "opAdd", "opChk", "done"}

\* 20.5.3: "A permit lasts through the return of a synchronous operation"
\* and "A caller's deadline does not prove that native work has stopped."
\* Every input in a running decode belongs to a call that is still counted.
\* This does not hold: a cancelled caller returns at once and the decode
\* that carries its inputs runs on.  BatchSeqKnown.cfg lists it.
ActiveCoversNativeWork ==
    epc = "eval" => \A r \in EntryJobs : pc[r] \in Counted

\* 20.5.3: "Check the backend's shutdown contract before reusing a handle."
\* A model that is not marked unloaded has a running engine, unless a decode
\* failed.  This does not hold: an Unload that times out clears the mark
\* after it has stopped the engine.  BatchSeqKnown.cfg lists it.
LoadedMeansRunning ==
    ~unloaded /\ engErr # "decode" => ~stopped

-----------------------------------------------------------------------------
(* Liveness.  Checked under Fairness. *)

\* Every call gets an answer, cancelled participants and the calls that
\* share a decode with them included.
RequestEnds ==
    \A r \in Requests : pc[r] \notin {"idle", "done"} ~> pc[r] = "done"

\* A caller waiting for a pool context is served or cancelled.
ContextWaitEnds ==
    \A r \in Requests : pc[r] = "acquire" ~> pc[r] # "acquire"

\* batchSeqEngine.stop returns.
StopReturns ==
    upc \in {"stop", "closeAdm", "closeShut", "wg"} ~> upc \in {"streams", "free", "failed", "done"}

\* Model.Unload returns.
UnloadEnds ==
    upc \in {"stop", "closeAdm", "closeShut", "wg", "streams", "free"}
        ~> upc \in {"failed", "done"}
=============================================================================
