---------------------------- MODULE BuckyStream ----------------------------
(***************************************************************************)
(* A model of one Bucky streaming session: model.Stream in                 *)
(* sdk/bucky/model/stream.go.  Its worker goroutine (run), a producer that *)
(* calls Feed and Reset, a consumer that reads Events, and callers of      *)
(* Close.  Bucky.tla models the handle the stream belongs to and treats    *)
(* the stream as one request; this file is what happens inside it.  The    *)
(* rules come from manual section 20.8.2 and from the doc comments in      *)
(* stream.go, which are the only statement of the streaming contract.      *)
(*                                                                         *)
(* Each action is one step that the Go code performs without another       *)
(* goroutine being able to observe a half-way state (one channel           *)
(* operation, or code that touches only what the worker owns).  The        *)
(* comment on each action names the Go code it stands for.  When that code *)
(* changes, change the action with it.                                     *)
(*                                                                         *)
(* Left out on purpose: samples, text, timestamps, prompt tokens and the   *)
(* voice-activity detector (when a heartbeat decodes, and whether it       *)
(* commits, is a free choice); the heartbeat period; how many events and   *)
(* batches the channels hold (InCap and EventsCap stand for 64 and 16);    *)
(* FeedPCM (it converts, then calls Feed); the order of events (one        *)
(* goroutine sends on one channel, so they arrive in the order sent); and  *)
(* a panic in a decode (nothing recovers it: the process ends).            *)
(*                                                                         *)
(* The producer is one goroutine, as stream.go requires of Feed: it calls  *)
(* Feed and Reset one after the other.  That is what gives "audio fed      *)
(* before a Reset" a meaning.  Close may come from any goroutine.          *)
(*                                                                         *)
(* Run:  the command is at the top of BuckyStream.cfg and                  *)
(*       BuckyStreamLive.cfg                                               *)
(***************************************************************************)
EXTENDS Integers, FiniteSets

CONSTANTS
    Closers,        \* goroutines that call Close
    InCap,          \* cap(s.inC)
    EventsCap,      \* cap(s.events)
    EmitResetEvent  \* StreamConfig.EmitResetEvent

ASSUME /\ InCap \in Nat \ {0}
       /\ EventsCap \in Nat \ {0}
       /\ EmitResetEvent \in BOOLEAN

VARIABLES
    w,            \* where the worker is
    job,          \* what the worker is decoding or emitting for
    pend,         \* the event a blocked emitEvent is holding
    buf,          \* s.buf: "empty" or "some"
    bufStale,     \* s.buf holds audio fed before a Reset that has been applied
    inQ,          \* len(s.inC)
    inStale,      \* how many of the oldest batches in s.inC were fed before
                  \* a Reset that the worker has taken
    evQ,          \* len(s.events)
    evCloses,     \* how many times close(s.events) ran
    doneCloses,   \* how many times close(s.doneC) ran
    released,     \* how many times s.release ran
    closeReq,     \* s.closeC is closed
    cpc,          \* cpc[c]: where Close caller c is
    p,            \* where the producer is
    pres,         \* what the producer's last call returned
    pexp,         \* the context of the producer's current call is done
    rdone,        \* the done channel of the Reset in hand is closed
    gone,         \* the consumer has stopped reading
    failed,       \* a decode has failed
    resetFailed,  \* the flush of the Reset in hand failed
    errQueued,    \* an EventError was put on s.events
    \* What has gone wrong so far; the rules below say these stay FALSE.
    sentOnClosed,   \* a send on s.events after close(s.events)
    sentAfterError, \* an event was put on s.events after the EventError
    mixed,          \* a decode ran over audio fed before an applied Reset
    okButFailed     \* Reset returned nil though its flush had failed

vars == <<w, job, pend, buf, bufStale, inQ, inStale, evQ, evCloses, doneCloses,
          released, closeReq, cpc, p, pres, pexp, rdone, gone, failed,
          resetFailed, errQueued, sentOnClosed, sentAfterError, mixed,
          okButFailed>>

evClosed == evCloses > 0
doneClosed == doneCloses > 0

TypeOK ==
    /\ w \in {"select", "decode", "emit", "reset2", "reset3",
              "exit1", "exit2", "exit3", "done"}
    /\ job \in {"none", "partial", "commit", "reset", "flush"}
    /\ pend \in {"none", "final", "error", "resetEv"}
    /\ buf \in {"empty", "some"}
    /\ bufStale \in BOOLEAN
    /\ inQ \in 0..InCap
    /\ inStale \in 0..InCap
    /\ evQ \in 0..EventsCap
    /\ evCloses \in 0..2
    /\ doneCloses \in 0..2
    /\ released \in 0..2
    /\ closeReq \in BOOLEAN
    /\ cpc \in [Closers -> {"idle", "first", "other", "returned"}]
    /\ p \in {"idle", "feed", "rsend", "rwait"}
    /\ pres \in {"none", "ok", "stopped", "closed", "ctx"}
    /\ pexp \in BOOLEAN
    /\ rdone \in BOOLEAN
    /\ gone \in BOOLEAN
    /\ failed \in BOOLEAN
    /\ resetFailed \in BOOLEAN
    /\ errQueued \in BOOLEAN
    /\ sentOnClosed \in BOOLEAN
    /\ sentAfterError \in BOOLEAN
    /\ mixed \in BOOLEAN
    /\ okButFailed \in BOOLEAN

\* newStreamWithVAD has returned: the worker is at its select.
Init ==
    /\ w = "select"
    /\ job = "none"
    /\ pend = "none"
    /\ buf = "empty"
    /\ bufStale = FALSE
    /\ inQ = 0
    /\ inStale = 0
    /\ evQ = 0
    /\ evCloses = 0
    /\ doneCloses = 0
    /\ released = 0
    /\ closeReq = FALSE
    /\ cpc = [c \in Closers |-> "idle"]
    /\ p = "idle"
    /\ pres = "none"
    /\ pexp = FALSE
    /\ rdone = FALSE
    /\ gone = FALSE
    /\ failed = FALSE
    /\ resetFailed = FALSE
    /\ errQueued = FALSE
    /\ sentOnClosed = FALSE
    /\ sentAfterError = FALSE
    /\ mixed = FALSE
    /\ okButFailed = FALSE

closeVars == <<closeReq, cpc>>
prodVars == <<p, pres, pexp>>
exitVars == <<evCloses, doneCloses, released>>
audioVars == <<buf, bufStale, inQ, inStale>>

-----------------------------------------------------------------------------
(* The worker: Stream.run. *)

\* Where the worker goes once the event it emitted for job j is sent or
\* given up.
After(j, e) ==
    CASE e = "error" -> "exit1"      \* run returns after an EventError
      [] e = "resetEv" -> "reset3"   \* doReset returns; close(rr.done) is next
      [] j = "commit" -> "select"    \* commit returns to the loop
      [] j = "reset" -> "reset2"     \* doReset goes on to clear the buffer
      [] OTHER -> "exit1"            \* finalFlush returns, then run

\* An event goes onto s.events.
Queue(e) ==
    /\ evQ' = evQ + 1
    /\ sentOnClosed' = (sentOnClosed \/ evClosed)
    /\ sentAfterError' = (sentAfterError \/ errQueued)
    /\ errQueued' = (errQueued \/ e = "error")

\* emitEvent, the first select: send if s.events has room, else go and block
\* in the second select.
Emit(j, e) ==
    IF evQ < EventsCap
    THEN /\ Queue(e)
         /\ w' = After(j, e)
         /\ pend' = "none"
    ELSE /\ w' = "emit"
         /\ pend' = e
         /\ UNCHANGED <<evQ, sentOnClosed, sentAfterError, errQueued>>

\* run, the select: samples := <-s.inC, appended to s.buf.
RecvIn ==
    /\ w = "select"
    /\ inQ > 0
    /\ inQ' = inQ - 1
    /\ buf' = "some"
    /\ IF inStale > 0
       THEN inStale' = inStale - 1 /\ bufStale' = TRUE
       ELSE UNCHANGED <<inStale, bufStale>>
    /\ UNCHANGED <<w, job, pend, evQ, exitVars, closeVars, prodVars, rdone,
                   gone, failed, resetFailed, errQueued, sentOnClosed,
                   sentAfterError, mixed, okButFailed>>

\* run, the select: rr := <-s.resetC, which is also the send in Reset; then
\* doReset up to its decode.  Every batch still in s.inC was accepted by a
\* Feed that returned before this Reset was called.  With FlushPending and
\* audio in the buffer the worker decodes it; otherwise it goes straight to
\* clearing.
RecvReset ==
    /\ w = "select"
    /\ p = "rsend"
    /\ p' = "rwait"
    /\ rdone' = FALSE
    /\ resetFailed' = FALSE
    /\ inStale' = inQ
    /\ job' = "reset"
    /\ \/ buf = "some" /\ w' = "decode"
       \/ w' = "reset2"
    /\ UNCHANGED <<pend, buf, bufStale, inQ, evQ, exitVars, closeVars, pres,
                   pexp, gone, failed, errQueued, sentOnClosed, sentAfterError,
                   mixed, okButFailed>>

\* run, the select: <-heartbeat.C, then process up to its decode: a partial
\* re-decode, or a commit (silence, cadence or the utterance cap).  A
\* heartbeat that decodes nothing changes nothing and is not a step.
Heartbeat ==
    /\ w = "select"
    /\ buf = "some"
    /\ w' = "decode"
    /\ job' \in {"partial", "commit"}
    /\ UNCHANGED <<pend, audioVars, evQ, exitVars, closeVars, prodVars, rdone,
                   gone, failed, resetFailed, errQueued, sentOnClosed,
                   sentAfterError, mixed, okButFailed>>

\* run, the select: <-s.closeC, then drainInput and finalFlush up to its
\* decode.  With an empty buffer finalFlush returns and so does run.
RecvClose ==
    /\ w = "select"
    /\ closeReq
    /\ inQ' = 0
    /\ inStale' = 0
    /\ buf' = IF inQ > 0 THEN "some" ELSE buf
    /\ bufStale' = (bufStale \/ inStale > 0)
    /\ job' = "flush"
    /\ w' = IF buf' = "some" THEN "decode" ELSE "exit1"
    /\ UNCHANGED <<pend, evQ, exitVars, closeVars, prodVars, rdone, gone,
                   failed, resetFailed, errQueued, sentOnClosed, sentAfterError,
                   mixed, okButFailed>>

\* s.decode returns a transcript (whisper.FullWithState, the only native
\* call on the stream's state).  What follows depends on who asked:
\*   process  emitPartial: a send that is dropped when s.events is full.
\*   commit   emitFinal, then the buffer keeps only its tail.
\*   doReset  emitFinal; the clearing is the next step.
\*   finalFlush  emitFinal, then run returns.
DecodeOk ==
    /\ w = "decode"
    /\ mixed' = (mixed \/ bufStale)
    /\ IF job = "partial"
       THEN /\ w' = "select"
            /\ IF evQ < EventsCap
               THEN Queue("partial")
               ELSE UNCHANGED <<evQ, sentOnClosed, sentAfterError, errQueued>>
            /\ UNCHANGED <<pend, buf, bufStale>>
       ELSE /\ Emit(job, "final")
            /\ IF job = "commit"
               THEN /\ buf' \in {"empty", "some"}
                    /\ bufStale' = (bufStale /\ buf' = "some")
               ELSE UNCHANGED <<buf, bufStale>>
    /\ UNCHANGED <<job, inQ, inStale, exitVars, closeVars, prodVars, rdone,
                   gone, failed, resetFailed, okButFailed>>

\* s.decode returns an error.  process and finalFlush hand it to run, which
\* calls emitEvent with the EventError and returns.  For doReset run closes
\* rr.done first: "close(rr.done)" comes before "s.emitEvent" in the error
\* branch.
DecodeFail ==
    /\ w = "decode"
    /\ failed' = TRUE
    /\ IF job = "reset"
       THEN rdone' = TRUE /\ resetFailed' = TRUE
       ELSE UNCHANGED <<rdone, resetFailed>>
    /\ Emit(job, "error")
    /\ UNCHANGED <<job, audioVars, exitVars, closeVars, prodVars, gone, mixed,
                   okButFailed>>

\* emitEvent, the second select: s.events <- event.
EmitSend ==
    /\ w = "emit"
    /\ evQ < EventsCap
    /\ Queue(pend)
    /\ w' = After(job, pend)
    /\ pend' = "none"
    /\ UNCHANGED <<job, audioVars, exitVars, closeVars, prodVars, rdone, gone,
                   failed, resetFailed, mixed, okButFailed>>

\* emitEvent, the second select: <-s.closeC.  The event is dropped.
EmitDrop ==
    /\ w = "emit"
    /\ closeReq
    /\ w' = After(job, pend)
    /\ pend' = "none"
    /\ UNCHANGED <<job, audioVars, evQ, exitVars, closeVars, prodVars, rdone,
                   gone, failed, resetFailed, errQueued, sentOnClosed,
                   sentAfterError, mixed, okButFailed>>

\* doReset: the buffer and the session state are cleared.  Then the
\* EventReset, when configured; otherwise doReset returns and run closes
\* rr.done.
ResetClear ==
    /\ w = "reset2"
    /\ buf' = "empty"
    /\ bufStale' = FALSE
    /\ IF EmitResetEvent
       THEN Emit("reset", "resetEv") /\ UNCHANGED rdone
       ELSE /\ w' = "select"
            /\ rdone' = TRUE
            /\ UNCHANGED <<pend, evQ, sentOnClosed, sentAfterError, errQueued>>
    /\ UNCHANGED <<job, inQ, inStale, exitVars, closeVars, prodVars, gone,
                   failed, resetFailed, mixed, okButFailed>>

\* run: close(rr.done) after doReset returned nil.
ResetAck ==
    /\ w = "reset3"
    /\ rdone' = TRUE
    /\ w' = "select"
    /\ UNCHANGED <<job, pend, audioVars, evQ, exitVars, closeVars, prodVars,
                   gone, failed, resetFailed, errQueued, sentOnClosed,
                   sentAfterError, mixed, okButFailed>>

\* run returns: the deferred close(s.events).
ExitEvents ==
    /\ w = "exit1"
    /\ evCloses' = evCloses + 1
    /\ w' = "exit2"
    /\ UNCHANGED <<job, pend, audioVars, evQ, doneCloses, released, closeVars,
                   prodVars, rdone, gone, failed, resetFailed, errQueued,
                   sentOnClosed, sentAfterError, mixed, okButFailed>>

\* run returns: the deferred s.release(): the VAD context is freed, the
\* state goes back to the pool and Bucky.releaseModel gives back the permit
\* and the count.
ExitRelease ==
    /\ w = "exit2"
    /\ released' = released + 1
    /\ w' = "exit3"
    /\ UNCHANGED <<job, pend, audioVars, evQ, evCloses, doneCloses, closeVars,
                   prodVars, rdone, gone, failed, resetFailed, errQueued,
                   sentOnClosed, sentAfterError, mixed, okButFailed>>

\* run returns: the deferred close(s.doneC).
ExitDone ==
    /\ w = "exit3"
    /\ doneCloses' = doneCloses + 1
    /\ w' = "done"
    /\ UNCHANGED <<job, pend, audioVars, evQ, evCloses, released, closeVars,
                   prodVars, rdone, gone, failed, resetFailed, errQueued,
                   sentOnClosed, sentAfterError, mixed, okButFailed>>

-----------------------------------------------------------------------------
(* The producer: Feed and Reset, called one after the other. *)

Return(result) ==
    /\ p' = "idle"
    /\ pres' = result
    /\ pexp' = FALSE

\* Feed is called: the first select, which looks at s.doneC only.
FeedCall ==
    /\ p = "idle"
    /\ IF doneClosed
       THEN pres' = "stopped" /\ UNCHANGED p
       ELSE p' = "feed" /\ UNCHANGED pres
    /\ UNCHANGED <<w, job, pend, audioVars, evQ, exitVars, closeVars, pexp,
                   rdone, gone, failed, resetFailed, errQueued, sentOnClosed,
                   sentAfterError, mixed, okButFailed>>

\* Feed, the second select: s.inC <- cp.  Feed returns nil.
FeedSend ==
    /\ p = "feed"
    /\ inQ < InCap
    /\ inQ' = inQ + 1
    /\ Return("ok")
    /\ UNCHANGED <<w, job, pend, buf, bufStale, inStale, evQ, exitVars,
                   closeVars, rdone, gone, failed, resetFailed, errQueued,
                   sentOnClosed, sentAfterError, mixed, okButFailed>>

\* Feed, the second select, or one of the selects in Reset: <-s.doneC
\* (ErrStreamStopped).
ProducerStopped ==
    /\ p # "idle"
    /\ doneClosed
    /\ Return("stopped")
    /\ UNCHANGED <<w, job, pend, audioVars, evQ, exitVars, closeVars, rdone,
                   gone, failed, resetFailed, errQueued, sentOnClosed,
                   sentAfterError, mixed, okButFailed>>

\* Feed, the second select, or the second select in Reset: <-s.closeC
\* ("stream closed").  The third select in Reset does not look at closeC.
ProducerClosed ==
    /\ p \in {"feed", "rsend"}
    /\ closeReq
    /\ Return("closed")
    /\ UNCHANGED <<w, job, pend, audioVars, evQ, exitVars, closeVars, rdone,
                   gone, failed, resetFailed, errQueued, sentOnClosed,
                   sentAfterError, mixed, okButFailed>>

\* Feed or Reset: <-ctx.Done().  A Reset that the worker has already taken
\* is still carried out.
ProducerCtx ==
    /\ p # "idle"
    /\ pexp
    /\ Return("ctx")
    /\ UNCHANGED <<w, job, pend, audioVars, evQ, exitVars, closeVars, rdone,
                   gone, failed, resetFailed, errQueued, sentOnClosed,
                   sentAfterError, mixed, okButFailed>>

\* Reset is called: the first select, which looks at s.doneC only.  The
\* send on s.resetC is RecvReset.
ResetCall ==
    /\ p = "idle"
    /\ IF doneClosed
       THEN pres' = "stopped" /\ UNCHANGED p
       ELSE p' = "rsend" /\ UNCHANGED pres
    /\ UNCHANGED <<w, job, pend, audioVars, evQ, exitVars, closeVars, pexp,
                   rdone, gone, failed, resetFailed, errQueued, sentOnClosed,
                   sentAfterError, mixed, okButFailed>>

\* Reset, the third select: <-done.  Reset returns nil.
ResetDone ==
    /\ p = "rwait"
    /\ rdone
    /\ okButFailed' = (okButFailed \/ resetFailed)
    /\ Return("ok")
    /\ UNCHANGED <<w, job, pend, audioVars, evQ, exitVars, closeVars, rdone,
                   gone, failed, resetFailed, errQueued, sentOnClosed,
                   sentAfterError, mixed>>

\* The environment: the context given to the producer's call is done.
Expire ==
    /\ p # "idle"
    /\ ~pexp
    /\ pexp' = TRUE
    /\ UNCHANGED <<w, job, pend, audioVars, evQ, exitVars, closeVars, p, pres,
                   rdone, gone, failed, resetFailed, errQueued, sentOnClosed,
                   sentAfterError, mixed, okButFailed>>

-----------------------------------------------------------------------------
(* Close and the consumer. *)

\* Close: closeOnce.Do.  The first caller closes s.closeC and waits for
\* s.doneC; a later caller waits inside Do until the first has returned.
CloseCall(c) ==
    /\ cpc[c] = "idle"
    /\ IF \A d \in Closers : cpc[d] = "idle"
       THEN /\ closeReq' = TRUE
            /\ cpc' = [cpc EXCEPT ![c] = "first"]
       ELSE /\ cpc' = [cpc EXCEPT ![c] = "other"]
            /\ UNCHANGED closeReq
    /\ UNCHANGED <<w, job, pend, audioVars, evQ, exitVars, prodVars, rdone,
                   gone, failed, resetFailed, errQueued, sentOnClosed,
                   sentAfterError, mixed, okButFailed>>

\* Close: <-s.doneC, and Do returns; or Do returns for a later caller.
CloseReturn(c) ==
    /\ \/ cpc[c] = "first" /\ doneClosed
       \/ cpc[c] = "other" /\ \E d \in Closers : cpc[d] = "returned"
    /\ cpc' = [cpc EXCEPT ![c] = "returned"]
    /\ UNCHANGED <<w, job, pend, audioVars, evQ, exitVars, closeReq, prodVars,
                   rdone, gone, failed, resetFailed, errQueued, sentOnClosed,
                   sentAfterError, mixed, okButFailed>>

\* The consumer: one receive from s.events.
Read ==
    /\ ~gone
    /\ evQ > 0
    /\ evQ' = evQ - 1
    /\ UNCHANGED <<w, job, pend, audioVars, exitVars, closeVars, prodVars,
                   rdone, gone, failed, resetFailed, errQueued, sentOnClosed,
                   sentAfterError, mixed, okButFailed>>

\* The environment: the consumer stops reading.
Abandon ==
    /\ ~gone
    /\ gone' = TRUE
    /\ UNCHANGED <<w, job, pend, audioVars, evQ, exitVars, closeVars, prodVars,
                   rdone, failed, resetFailed, errQueued, sentOnClosed,
                   sentAfterError, mixed, okButFailed>>

-----------------------------------------------------------------------------
\* Steps of the worker that are certain to be taken once they can be.
WorkerStep ==
    \/ DecodeOk \/ EmitSend \/ EmitDrop \/ ResetClear \/ ResetAck
    \/ ExitEvents \/ ExitRelease \/ ExitDone

ProducerStep == FeedSend \/ ProducerStopped \/ ProducerClosed \/ ProducerCtx \/ ResetDone

Next ==
    \/ RecvIn \/ RecvReset \/ Heartbeat \/ RecvClose
    \/ WorkerStep \/ DecodeFail
    \/ FeedCall \/ ResetCall \/ ProducerStep \/ Expire
    \/ \E c \in Closers : CloseCall(c) \/ CloseReturn(c)
    \/ Read \/ Abandon

\* Code that has started keeps running.  New calls, a failing decode, a
\* context that ends, a consumer that stops reading and the call of Close
\* are up to the environment and may never happen.
Fairness ==
    /\ WF_vars(WorkerStep)
    \* select picks at random among the cases that are ready, so a case that
    \* is ready again and again is not passed over for ever.
    /\ SF_vars(RecvIn)
    /\ SF_vars(RecvReset)
    /\ SF_vars(RecvClose)
    /\ WF_vars(ProducerStep)
    /\ \A c \in Closers : WF_vars(CloseReturn(c))
    \* A consumer that has not stopped reading reads.
    /\ WF_vars(Read)

Spec == Init /\ [][Next]_vars /\ Fairness

-----------------------------------------------------------------------------
(* Safety.  Each of these must hold in every reachable state. *)

\* The events channel is closed once, and nothing is sent on it afterwards
\* (either would panic).
EventsClosedOnce == evCloses <= 1
NoSendOnClosed == ~sentOnClosed

\* Events: "It is closed after Close finishes its final flush, or after an
\* EventError."  At most one EventError is sent and nothing follows it.
ErrorIsLast == ~sentAfterError
ErrorThenClose == errQueued => w \in {"exit1", "exit2", "exit3", "done"}

\* 20.8.2: "A live SDK stream holds both until its worker exits ...  A
\* terminal worker error also releases resources."  The release function
\* runs once, after the last decode and after the events channel is closed,
\* and doneC is closed once, after it.
ReleasedOnce == released <= 1
DoneClosedOnce == doneCloses <= 1
ReleaseOrder ==
    /\ released = 1 => evClosed /\ w \in {"exit3", "done"}
    /\ doneClosed => released = 1 /\ w = "done"

\* 20.8.2: "Normal close requests a final flush and waits for completion."
\* Close: "blocks until the worker has exited".  A Close that returned,
\* first caller or not, found the worker gone and everything released.
CloseWaitsForWorker ==
    \A c \in Closers : cpc[c] = "returned" => doneClosed /\ released = 1

\* 20.8.2: "Keep close idempotent".  closeC is closed by one caller only.
CloseOnce == Cardinality({c \in Closers : cpc[c] = "first"}) <= 1

\* The buffer holds audio from before an applied Reset only if a batch was
\* still queued when the worker took that Reset.  (Where the model's
\* bookkeeping for ResetIsolatesAudio is consistent.)
StaleBounded == inStale <= inQ

-----------------------------------------------------------------------------
(* Rules the code is known to break; BuckyStreamKnown.cfg lists them. *)

\* Reset: "Reset clears the audio buffer and rolling linguistic context so
\* the same Stream can begin a fresh logical session".  No decode after a
\* Reset runs over audio that a Feed accepted before that Reset was called.
ResetIsolatesAudio == ~mixed

\* Reset: "Reset blocks until any in-flight decode finishes and the worker
\* has applied the reset."  A Reset that returns nil was applied.
ResetNilMeansApplied == ~okButFailed

\* Close: "performs one final flush over remaining audio".  When a stream
\* that did not fail has ended, no batch that Feed accepted is left behind.
NoAudioLeftBehind == w = "done" /\ ~failed => inQ = 0

-----------------------------------------------------------------------------
(* Liveness.  Checked under Fairness. *)

\* 20.8.2: "Normal close requests a final flush and waits for completion."
\* Once Close is called the worker exits, whatever the consumer does, and
\* every Close returns.
CloseEndsStream == closeReq ~> w = "done"
CloseReturns == \A c \in Closers : cpc[c] # "idle" ~> cpc[c] = "returned"

\* 20.8.2: "A terminal worker error also releases resources."  A stream
\* whose decode failed releases, unless its consumer stopped reading and
\* nobody calls Close.
FailedStreamReleases == failed ~> (released = 1 \/ (gone /\ ~closeReq))

\* A Feed or a Reset returns, unless the consumer stopped reading and
\* nobody calls Close.
ProducerReturns == p # "idle" ~> (p = "idle" \/ (gone /\ ~closeReq))

\* The same two without the exception.  They fail: BuckyStreamKnown.cfg.
FailedStreamAlwaysReleases == failed ~> released = 1
ProducerAlwaysReturns == p # "idle" ~> p = "idle"
=============================================================================
