---------------------------- MODULE PoolEngine ----------------------------
(***************************************************************************)
(* A model of sdk/pool/engine: acquisition, shared loads, reservations,    *)
(* eviction and shutdown.  Manual sections 20.5.2 and 20.5.3 state the     *)
(* rules; the invariants at the end of this file are those rules.          *)
(*                                                                         *)
(* Each action is one step that the Go code performs without another       *)
(* goroutine being able to observe a half-way state (one mutex section,    *)
(* one atomic operation, or one call into the cache).  The comment on      *)
(* each action names the Go code it stands for.  When that code changes,   *)
(* change the action with it.                                              *)
(*                                                                         *)
(* Left out on purpose: which idle entry the policy prefers (any idle      *)
(* entry may be chosen), GPU devices (one budget), wall-clock timeouts,    *)
(* and a caller that stops waiting for a shared load.                      *)
(*                                                                         *)
(* Run:  the command is at the top of PoolEngine.cfg and PoolEngineLive.cfg *)
(***************************************************************************)
EXTENDS Integers, FiniteSets

CONSTANTS
    Keys,                \* model keys
    Clients,             \* concurrent callers of Acquire
    MaxItems,            \* Config.MaxItems
    Budget,              \* the resource manager's memory budget
    Size,                \* Size[k]: planned footprint of key k
    NativeUnloadCanFail, \* TRUE: model.Unload may fail after the handle is marked unloaded
    PollBeatsLoad,       \* TRUE: a 25 ms eviction poll never misses a whole model load
    NoClient

ASSUME /\ MaxItems \in Nat \ {0}
       /\ Budget \in Nat
       /\ Size \in [Keys -> 1..Budget]   \* checkRequestFitsBudget rejects the rest
       /\ NativeUnloadCanFail \in BOOLEAN
       /\ PollBeatsLoad \in BOOLEAN
       /\ NoClient \notin Clients

VARIABLES
    cache,     \* keys the cache returns on lookup
    live,      \* live[k]: native handles that exist for k and are not unloaded
    zombie,    \* keys whose handle is marked unloaded but whose native unload failed
    tickets,   \* Pool.tickets
    reserved,  \* the resource manager's reservations
    items,     \* Pool.itemsInPool
    active,    \* active[k]: ActiveStreams of the handle for k
    evState,   \* evState[k]: progress of the eviction callback for k
    evErr,     \* Pool.evictionErrs
    pc,        \* pc[c]: where client c is
    key,       \* key[c]: the key client c asked for
    victim,    \* victim[c]: the entry client c is waiting to see evicted
    stale,     \* stale[c]: c holds a handle that has since been unloaded
    lastErr,   \* lastErr[c]: why c's last request failed
    leader,    \* leader[k]: the client running the shared load for k
    shut,      \* Pool.shuttingDown
    spc        \* where Shutdown is

vars == <<cache, live, zombie, tickets, reserved, items, active, evState,
          evErr, pc, key, victim, stale, lastErr, leader, shut, spc>>

poolVars == <<cache, live, zombie, tickets, reserved, items, evState, evErr>>

RECURSIVE Sum(_)
Sum(S) == IF S = {} THEN 0
          ELSE LET k == CHOOSE x \in S : TRUE IN Size[k] + Sum(S \ {k})

Used == Sum(reserved)

\* Clients inside the shared load function (Pool.loads counts them).
InFlight == {c \in Clients : pc[c] \in {"reserve", "evwait", "loading", "store", "count"}}

Errors == {"none", "closed", "busy", "duplicate", "evict", "load", "unloaded"}

TypeOK ==
    /\ cache \subseteq Keys
    /\ live \in [Keys -> Nat]
    /\ zombie \subseteq Keys
    /\ tickets \subseteq Keys
    /\ reserved \subseteq Keys
    /\ items \in Int
    /\ active \in [Keys -> Nat]
    /\ evState \in [Keys -> {"none", "queued", "unloaded", "counted"}]
    /\ evErr \in [Keys -> BOOLEAN]
    /\ pc \in [Clients -> {"idle", "sf", "wait", "begin", "reserve", "evwait",
                           "loading", "store", "count", "have", "using"}]
    /\ key \in [Clients -> Keys]
    /\ victim \in [Clients -> Keys]
    /\ stale \in [Clients -> BOOLEAN]
    /\ lastErr \in [Clients -> Errors]
    /\ leader \in [Keys -> Clients \cup {NoClient}]
    /\ shut \in BOOLEAN
    /\ spc \in {"run", "loads", "items", "ok", "err"}

Init ==
    /\ cache = {}
    /\ live = [k \in Keys |-> 0]
    /\ zombie = {}
    /\ tickets = {}
    /\ reserved = {}
    /\ items = 0
    /\ active = [k \in Keys |-> 0]
    /\ evState = [k \in Keys |-> "none"]
    /\ evErr = [k \in Keys |-> FALSE]
    /\ pc = [c \in Clients |-> "idle"]
    /\ key \in [Clients -> Keys]
    /\ victim \in [Clients -> Keys]
    /\ stale = [c \in Clients |-> FALSE]
    /\ lastErr = [c \in Clients |-> "none"]
    /\ leader = [k \in Keys |-> NoClient]
    /\ shut = FALSE
    /\ spc = "run"

-----------------------------------------------------------------------------
\* The shared load for key[c] returns.  The leader and every caller waiting
\* on the same key receive the same result (singleflight).
Finish(c, ok, err) ==
    LET k     == key[c]
        group == {c} \cup {w \in Clients : pc[w] = "wait" /\ key[w] = k}
    IN  /\ pc' = [x \in Clients |->
                    IF x \in group THEN (IF ok THEN "have" ELSE "idle") ELSE pc[x]]
        /\ stale' = [x \in Clients |->
                       IF x \in group THEN (ok /\ stale[c]) ELSE stale[x]]
        /\ lastErr' = [x \in Clients |-> IF x \in group THEN err ELSE lastErr[x]]
        /\ leader' = [leader EXCEPT ![k] = NoClient]

\* The handle for k is marked unloaded.  Every caller that was given it but
\* has not been admitted yet now holds a handle that refuses work.
MarkStale(k) ==
    stale' = [x \in Clients |->
                IF key[x] = k /\ pc[x] \in {"count", "have"} THEN TRUE ELSE stale[x]]

\* cache.Invalidate(k): the entry leaves the cache at once and the deletion
\* callback runs later on another goroutine.
Remove(k) ==
    /\ cache' = cache \ {k}
    /\ evState' = [evState EXCEPT ![k] = "queued"]

-----------------------------------------------------------------------------
\* Acquire, first mutex section: refuse after shutdown, else look up the key.
Start(c, k) ==
    /\ pc[c] = "idle"
    /\ ~shut
    /\ key' = [key EXCEPT ![c] = k]
    /\ lastErr' = [lastErr EXCEPT ![c] = "none"]
    /\ stale' = [stale EXCEPT ![c] = FALSE]
    /\ pc' = [pc EXCEPT ![c] = IF k \in cache THEN "have" ELSE "sf"]
    /\ UNCHANGED <<poolVars, active, victim, leader, shut, spc>>

\* loadGroup.DoChan: become the leader or wait for the load in flight.
Join(c) ==
    /\ pc[c] = "sf"
    /\ IF leader[key[c]] = NoClient
       THEN /\ leader' = [leader EXCEPT ![key[c]] = c]
            /\ pc' = [pc EXCEPT ![c] = "begin"]
       ELSE /\ pc' = [pc EXCEPT ![c] = "wait"]
            /\ UNCHANGED leader
    /\ UNCHANGED <<poolVars, active, key, victim, stale, lastErr, shut, spc>>

\* beginLoad and the second cache lookup.
Begin(c) ==
    /\ pc[c] = "begin"
    /\ IF shut THEN Finish(c, FALSE, "closed")
       ELSE IF key[c] \in cache THEN Finish(c, TRUE, "none")
       ELSE /\ pc' = [pc EXCEPT ![c] = "reserve"]
            /\ UNCHANGED <<stale, lastErr, leader>>
    /\ UNCHANGED <<poolVars, active, key, victim, shut, spc>>

\* evictOneIdle up to and including cache.Invalidate(victim).
EvictIdle(c) ==
    LET idle == {v \in cache \ {key[c]} : active[v] = 0}
    IN  IF idle = {}
        THEN /\ Finish(c, FALSE, "busy")
             /\ UNCHANGED <<cache, evState, evErr, victim>>
        ELSE \E v \in idle :
               /\ Remove(v)
               /\ evErr' = [evErr EXCEPT ![v] = FALSE]
               /\ victim' = [victim EXCEPT ![c] = v]
               /\ pc' = [pc EXCEPT ![c] = "evwait"]
               /\ UNCHANGED <<stale, lastErr, leader>>

\* One pass of the loop in reserveWithEviction.
Reserve(c) ==
    LET k == key[c]
    IN  /\ pc[c] = "reserve"
        /\ IF items >= MaxItems
           THEN EvictIdle(c) /\ UNCHANGED reserved
           ELSE IF k \in reserved
           THEN /\ Finish(c, FALSE, "duplicate")      \* resman.ErrDuplicateKey
                /\ UNCHANGED <<cache, evState, evErr, victim, reserved>>
           ELSE IF Used + Size[k] <= Budget
           THEN /\ reserved' = reserved \cup {k}
                /\ pc' = [pc EXCEPT ![c] = "loading"]
                /\ UNCHANGED <<cache, evState, evErr, victim, stale, lastErr, leader>>
           ELSE EvictIdle(c) /\ UNCHANGED reserved
        /\ UNCHANGED <<live, zombie, tickets, items, active, key, shut, spc>>

\* The polling loop at the end of evictOneIdle.
EvictWait(c) ==
    /\ pc[c] = "evwait"
    /\ IF evErr[victim[c]] THEN Finish(c, FALSE, "evict")
       ELSE IF victim[c] \notin tickets /\ items < MaxItems + 1
            THEN /\ pc' = [pc EXCEPT ![c] = "reserve"]
                 /\ UNCHANGED <<stale, lastErr, leader>>
            \* The loop looks at the load context only after the two checks above.
            ELSE shut /\ Finish(c, FALSE, "closed")
    /\ UNCHANGED <<poolVars, active, key, victim, shut, spc>>

\* loader.Load and Validate.  A failure releases the reservation.
Load(c) ==
    LET k == key[c]
    IN  /\ pc[c] = "loading"
        /\ \/ /\ live' = [live EXCEPT ![k] = @ + 1]
              /\ pc' = [pc EXCEPT ![c] = "store"]
              /\ UNCHANGED <<reserved, stale, lastErr, leader>>
           \/ /\ reserved' = reserved \ {k}
              /\ Finish(c, FALSE, "load")
              /\ UNCHANGED live
        /\ UNCHANGED <<cache, zombie, tickets, items, active, evState, evErr,
                       key, victim, shut, spc>>

\* A caller in the eviction wait whose next poll lets it continue.
CanProceed(w) ==
    /\ pc[w] = "evwait"
    /\ ~evErr[victim[w]]
    /\ ~shut
    /\ victim[w] \notin tickets
    /\ items < MaxItems + 1

\* storeLoaded: storeTicket and cache.Set.
\*
\* The eviction wait takes "no ticket for the victim" as "the victim is gone".
\* If the victim were unloaded, loaded again and stored between two polls, the
\* waiter would see a ticket again and wait out its 60 second timeout.  A load
\* takes far longer than one poll, so with PollBeatsLoad a waiter that can
\* continue does so before the same key is stored again.  Safety runs leave
\* it FALSE and check every interleaving.
Store(c) ==
    /\ pc[c] = "store"
    /\ PollBeatsLoad => \A w \in Clients : ~(CanProceed(w) /\ victim[w] = key[c])
    /\ tickets' = tickets \cup {key[c]}
    /\ cache' = cache \cup {key[c]}
    /\ pc' = [pc EXCEPT ![c] = "count"]
    /\ UNCHANGED <<live, zombie, reserved, items, active, evState, evErr,
                   key, victim, stale, lastErr, leader, shut, spc>>

\* storeLoaded: itemsInPool.Add(1), then the result of the shared load.
\* A handle stored after shutdown began is invalidated and never returned.
Count(c) ==
    LET k == key[c]
    IN  /\ pc[c] = "count"
        /\ items' = items + 1
        /\ IF shut
           THEN /\ Finish(c, FALSE, "closed")
                /\ IF k \in cache THEN Remove(k) ELSE UNCHANGED <<cache, evState>>
           ELSE /\ Finish(c, TRUE, "none")
                /\ UNCHANGED <<cache, evState>>
        /\ UNCHANGED <<live, zombie, tickets, reserved, active, evErr,
                       key, victim, shut, spc>>

\* acquireAdmission: an unloaded handle refuses, a loaded one counts the caller.
Admit(c) ==
    /\ pc[c] = "have"
    /\ IF stale[c] \/ key[c] \in zombie
       THEN /\ pc' = [pc EXCEPT ![c] = "idle"]
            /\ lastErr' = [lastErr EXCEPT ![c] = "unloaded"]
            /\ UNCHANGED active
       ELSE /\ pc' = [pc EXCEPT ![c] = "using"]
            /\ active' = [active EXCEPT ![key[c]] = @ + 1]
            /\ UNCHANGED lastErr
    /\ UNCHANGED <<poolVars, key, victim, stale, leader, shut, spc>>

\* releaseAdmission.
Release(c) ==
    /\ pc[c] = "using"
    /\ active' = [active EXCEPT ![key[c]] = @ - 1]
    /\ pc' = [pc EXCEPT ![c] = "idle"]
    /\ UNCHANGED <<poolVars, key, victim, stale, lastErr, leader, shut, spc>>

-----------------------------------------------------------------------------
\* Pool.Invalidate, and idle expiry (TTL), which removes an entry the same way.
Invalidate(k) ==
    /\ k \in cache
    /\ Remove(k)
    /\ evErr' = [evErr EXCEPT ![k] = FALSE]
    /\ UNCHANGED <<live, zombie, tickets, reserved, items, active, pc, key,
                   victim, stale, lastErr, leader, shut, spc>>

\* The cache holds more than MaximumSize entries and drops one of its choice.
Overflow(k) ==
    /\ Cardinality(cache) > MaxItems
    /\ k \in cache
    /\ Remove(k)
    /\ UNCHANGED <<live, zombie, tickets, reserved, items, active, evErr, pc,
                   key, victim, stale, lastErr, leader, shut, spc>>

\* restoreAfterFailedEviction.
Restore(k) ==
    /\ cache' = cache \cup {k}
    /\ evErr' = [evErr EXCEPT ![k] = TRUE]
    /\ evState' = [evState EXCEPT ![k] = "none"]

\* The eviction callback through Unload.  Kronk.Unload marks the handle
\* unloaded only while no stream is active, under the lock admission takes.
EvictRun(k) ==
    /\ evState[k] = "queued"
    /\ IF active[k] > 0 \/ k \in zombie
       THEN Restore(k) /\ UNCHANGED <<live, zombie, stale>>
       ELSE \/ /\ live' = [live EXCEPT ![k] = @ - 1]
               /\ MarkStale(k)
               /\ evErr' = [evErr EXCEPT ![k] = FALSE]
               /\ evState' = [evState EXCEPT ![k] = "unloaded"]
               /\ UNCHANGED <<cache, zombie>>
            \/ /\ NativeUnloadCanFail
               /\ zombie' = zombie \cup {k}
               /\ MarkStale(k)
               /\ Restore(k)
               /\ UNCHANGED live
    /\ UNCHANGED <<tickets, reserved, items, active, pc, key, victim, lastErr,
                   leader, shut, spc>>

\* The eviction callback: itemsInPool.Add(-1).
EvictCount(k) ==
    /\ evState[k] = "unloaded"
    /\ items' = items - 1
    /\ evState' = [evState EXCEPT ![k] = "counted"]
    /\ UNCHANGED <<cache, live, zombie, tickets, reserved, active, evErr, pc,
                   key, victim, stale, lastErr, leader, shut, spc>>

\* The eviction callback: takeTicket and resman.Release.
EvictRelease(k) ==
    /\ evState[k] = "counted"
    /\ IF k \in tickets
       THEN tickets' = tickets \ {k} /\ reserved' = reserved \ {k}
       ELSE UNCHANGED <<tickets, reserved>>
    /\ evState' = [evState EXCEPT ![k] = "none"]
    /\ UNCHANGED <<cache, live, zombie, items, active, evErr, pc, key, victim,
                   stale, lastErr, leader, shut, spc>>

-----------------------------------------------------------------------------
RemoveAll ==
    /\ cache' = {}
    /\ evState' = [k \in Keys |-> IF k \in cache THEN "queued" ELSE evState[k]]

\* Shutdown: set the flag, cancel loads, InvalidateAll.  storeLoaded holds the
\* same mutex, so this cannot fall between its two steps.
ShutdownBegin ==
    /\ spc = "run"
    /\ \A c \in Clients : pc[c] # "count"
    /\ shut' = TRUE
    /\ evErr' = [k \in Keys |-> FALSE]
    /\ RemoveAll
    /\ spc' = "loads"
    /\ UNCHANGED <<live, zombie, tickets, reserved, items, active, pc, key,
                   victim, stale, lastErr, leader>>

\* Shutdown: loads.Wait returned, InvalidateAll again.
ShutdownLoadsDone ==
    /\ spc = "loads"
    /\ InFlight = {}
    /\ RemoveAll
    /\ spc' = "items"
    /\ UNCHANGED <<live, zombie, tickets, reserved, items, active, evErr, pc,
                   key, victim, stale, lastErr, leader, shut>>

\* Shutdown: the final loop over itemsInPool.
ShutdownDrain ==
    /\ spc = "items"
    /\ \/ items <= 0 /\ spc' = "ok"
       \/ items > 0 /\ (\E k \in Keys : evErr[k]) /\ spc' = "err"
    /\ UNCHANGED <<poolVars, active, pc, key, victim, stale, lastErr, leader, shut>>

-----------------------------------------------------------------------------
ClientStep(c) ==
    \/ Join(c) \/ Begin(c) \/ Reserve(c) \/ EvictWait(c) \/ Load(c)
    \/ Store(c) \/ Count(c) \/ Admit(c) \/ Release(c)

CallbackStep(k) == EvictRun(k) \/ EvictCount(k) \/ EvictRelease(k)

ShutdownStep == ShutdownLoadsDone \/ ShutdownDrain

Next ==
    \/ \E c \in Clients : ClientStep(c) \/ \E k \in Keys : Start(c, k)
    \/ \E k \in Keys : CallbackStep(k) \/ Invalidate(k) \/ Overflow(k)
    \/ ShutdownBegin
    \/ ShutdownStep

\* Code that has started keeps running.  New requests, invalidation and the
\* start of shutdown are up to the environment and may never happen.
Fairness ==
    /\ \A c \in Clients : WF_vars(ClientStep(c))
    \* A waiter that can leave the eviction wait again and again does leave.
    \* Without this, repeated Invalidate calls can clear the eviction error
    \* just before every poll.
    /\ \A c \in Clients : SF_vars(EvictWait(c))
    /\ \A k \in Keys : WF_vars(CallbackStep(k)) /\ WF_vars(Overflow(k))
    /\ WF_vars(ShutdownStep)

Spec == Init /\ [][Next]_vars /\ Fairness

-----------------------------------------------------------------------------
(* Safety.  Each of these must hold in every reachable state. *)

\* One key never has two native handles.
SingleLiveHandle == \A k \in Keys : live[k] <= 1

\* 20.5.2: "Do not report available memory while the backend still owns it."
MemoryAccounted == \A k \in Keys : live[k] > 0 => k \in reserved

\* The budget is never oversubscribed.
BudgetRespected == Used <= Budget

\* A pool ticket always stands for a reservation.
TicketsReserved == tickets \subseteq reserved

\* 20.5.2: "If a load fails ... clean up the unpublished handle and
\* reservation."  A reservation always has an owner: a load in flight, a
\* live handle, or an eviction callback that has not released it yet.
NoOrphanReservation ==
    \A k \in reserved :
        \/ live[k] > 0
        \/ evState[k] # "none"
        \/ \E c \in Clients : key[c] = k /\ pc[c] \in {"loading", "store", "count"}

\* 20.5.3: active use keeps the context alive.
NoUseAfterUnload ==
    \A c \in Clients : pc[c] = "using" => live[key[c]] > 0 /\ key[c] \notin zombie

\* 20.5.2: "publish only a fully initialized, validated handle."
CacheHoldsLiveHandles == \A k \in cache : live[k] > 0 /\ evState[k] = "none"

\* Config.MaxItems bounds the handles that exist at once.
CapRespected == Cardinality({k \in Keys : live[k] > 0}) <= MaxItems

\* A lookup never returns a handle that can no longer serve a request.
NoZombieInCache == cache \cap zombie = {}

\* Acquire never fails with an internal bookkeeping error.
NoDuplicateKeyError == \A c \in Clients : lastErr[c] # "duplicate"

\* A handle returned by Acquire can be used.  The manual says a returned
\* handle is not a lease, so this is expected to fail; the trace shows the
\* shortest way a request is handed a handle that then refuses it.
AcquiredHandleUsable == \A c \in Clients : lastErr[c] # "unloaded"

\* A successful Shutdown leaves nothing loaded and nothing reserved.
ShutdownReleasesAll ==
    spc = "ok" => /\ \A k \in Keys : live[k] = 0
                  /\ reserved = {}

\* With nothing in motion, the counter matches the cache.
CounterMatchesCache ==
    (/\ \A k \in Keys : evState[k] = "none"
     /\ \A c \in Clients : pc[c] \notin {"store", "count"})
    => items = Cardinality(cache)

-----------------------------------------------------------------------------
(* Liveness.  Checked under Fairness. *)

\* A caller waiting for an eviction is not left waiting.  The code bounds
\* this wait with a 60 second timeout; this checks it is never needed.
EvictWaitEnds == \A c \in Clients : pc[c] = "evwait" ~> pc[c] # "evwait"

\* Every request that entered Acquire gets an answer.
\*
\* This does not hold in the model.  With a tight cap or budget, a caller
\* loading one key can be kept out forever by callers that keep reloading
\* another: each reload refills the pool just before the next attempt.  The
\* code ends this with an error after 64 attempts (maxAttempts), which the
\* model leaves out.  PoolEngineKnown.cfg lists it.
AcquireReturns ==
    \A c \in Clients : pc[c] \in {"sf", "wait", "begin", "reserve", "evwait",
                                  "loading", "store", "count"}
                       ~> pc[c] \in {"idle", "have"}

\* Once Shutdown starts it finishes.
ShutdownEnds == spc = "loads" ~> spc \in {"ok", "err"}
=============================================================================
