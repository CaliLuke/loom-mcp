---------------------------- MODULE MCPTasks ----------------------------
(***************************************************************************)
(* Bounded safety model of one MCP Tasks extension (SEP-2663) task.       *)
(*                                                                         *)
(* One tools/call creates at most one task. The task record lives in a    *)
(* durable store that every replica shares. Workers run attempts of the   *)
(* tool. An attempt ends completed, failed, cancelled or input_required.  *)
(* tasks/update answers outstanding input keys; when none remain, a new   *)
(* attempt generation starts. Workers can crash, and a lease takeover can *)
(* run a duplicate attempt of the same generation. The store discards the *)
(* task at any point after creation to model TTL expiry.                  *)
(*                                                                         *)
(* Fault selects one deliberately broken rule. "none" is the safe design. *)
(***************************************************************************)
EXTENDS Naturals, FiniteSets

CONSTANTS Workers, Principals, Owner, Keys, MaxGen, Fault

Terminal == {"completed", "failed", "cancelled"}
Statuses == {"working", "input_required"} \cup Terminal
Outcomes == {"completed", "failed", "cancelled", "input_required"}
Faults == {"none", "respond_before_create", "task_without_opt_in",
           "unfenced_commit", "cancel_overwrites_terminal",
           "accept_unissued_key", "reissue_key", "commit_after_expiry",
           "skip_owner_check", "cancel_without_request",
           "cancel_lost_on_input"}

ASSUME Owner \in Principals
ASSUME Fault \in Faults
ASSUME MaxGen \in Nat \ {0}

VARIABLES
  call,          \* client view of its tools/call
  optIn,         \* the call declared the tasks extension in _meta
  exists,        \* durable task record is present
  gone,          \* the record was discarded after TTL
  status,        \* durable task status
  gen,           \* current attempt generation
  outstanding,   \* input keys issued and not yet answered
  answered,      \* input keys answered by tasks/update
  issued,        \* every input key issued over the task's lifetime
  cancelReq,     \* durable cancel intent
  attempt,       \* worker -> generation it runs, 0 when idle
  commits,       \* history: generation -> accepted commits
  cancelEver,    \* history: an authorized tasks/cancel was accepted
  foreignEffect, \* history: a non-owner request changed the task
  termSnap,      \* history: first terminal status, or "none"
  rounds         \* history: number of input_required commits

vars == <<call, optIn, exists, gone, status, gen, outstanding, answered,
          issued, cancelReq, attempt, commits, cancelEver, foreignEffect,
          termSnap, rounds>>

TypeOK ==
  /\ call \in {"idle", "pending", "created", "task", "sync"}
  /\ optIn \in BOOLEAN
  /\ exists \in BOOLEAN
  /\ gone \in BOOLEAN
  /\ status \in Statuses
  /\ gen \in 0..MaxGen
  /\ outstanding \subseteq Keys
  /\ answered \subseteq Keys
  /\ issued \subseteq Keys
  /\ cancelReq \in BOOLEAN
  /\ attempt \in [Workers -> 0..MaxGen]
  /\ commits \in [1..MaxGen -> 0..Cardinality(Workers)]
  /\ cancelEver \in BOOLEAN
  /\ foreignEffect \in BOOLEAN
  /\ termSnap \in {"none"} \cup Terminal
  /\ rounds \in 0..MaxGen

Init ==
  /\ call = "idle"
  /\ optIn = FALSE
  /\ exists = FALSE
  /\ gone = FALSE
  /\ status = "working"
  /\ gen = 0
  /\ outstanding = {}
  /\ answered = {}
  /\ issued = {}
  /\ cancelReq = FALSE
  /\ attempt = [w \in Workers |-> 0]
  /\ commits = [g \in 1..MaxGen |-> 0]
  /\ cancelEver = FALSE
  /\ foreignEffect = FALSE
  /\ termSnap = "none"
  /\ rounds = 0

History == <<commits, cancelEver, foreignEffect, termSnap, rounds>>
Record == <<exists, gone, status, gen, outstanding, answered, issued, cancelReq>>

NextSnap(s) == IF termSnap = "none" /\ s \in Terminal THEN s ELSE termSnap

\* The client sends tools/call, with or without the extension declaration.
Call(o) ==
  /\ call = "idle"
  /\ call' = "pending"
  /\ optIn' = o
  /\ UNCHANGED <<Record, attempt, History>>

\* The server durably creates the task. Only an opted-in call may create one.
Create ==
  /\ call = "pending"
  /\ optIn \/ Fault = "task_without_opt_in"
  /\ call' = "created"
  /\ exists' = TRUE
  /\ status' = "working"
  /\ gen' = 1
  /\ UNCHANGED <<optIn, gone, outstanding, answered, issued, cancelReq,
                 attempt, History>>

\* CreateTaskResult is sent only after the record is durable.
RespondTask ==
  /\ call = "created"
  /\ call' = "task"
  /\ UNCHANGED <<optIn, Record, attempt, History>>

\* Fault: the server answers before the record is durable.
RespondEarly ==
  /\ Fault = "respond_before_create"
  /\ call = "pending"
  /\ optIn
  /\ call' = "task"
  /\ UNCHANGED <<optIn, Record, attempt, History>>

\* A call that did not opt in runs synchronously (or gets -32021).
RunSync ==
  /\ call = "pending"
  /\ ~optIn
  /\ call' = "sync"
  /\ UNCHANGED <<optIn, Record, attempt, History>>

\* A worker leases the current generation. Two workers may hold the same
\* generation after a lease takeover; that is at-least-once execution.
Claim(w) ==
  /\ attempt[w] = 0
  /\ exists
  /\ status = "working"
  /\ gen > 0
  /\ attempt' = [attempt EXCEPT ![w] = gen]
  /\ UNCHANGED <<call, optIn, Record, History>>

Crash(w) ==
  /\ attempt[w] # 0
  /\ attempt' = [attempt EXCEPT ![w] = 0]
  /\ UNCHANGED <<call, optIn, Record, History>>

\* The commit fence: the record exists, is working, and is still at the
\* attempt's generation.
Fenced(w) ==
  CASE Fault = "unfenced_commit" -> attempt[w] # 0 /\ exists
    [] Fault = "commit_after_expiry" -> attempt[w] = gen /\ status = "working"
    [] OTHER -> attempt[w] = gen /\ status = "working" /\ exists

\* The stored status for an attempt outcome. A cancel intent recorded while
\* the attempt ran wins over a request for more input.
Stored(o) ==
  IF o = "input_required" /\ cancelReq /\ Fault # "cancel_lost_on_input"
  THEN "cancelled"
  ELSE o

NewKeys ==
  IF Fault = "reissue_key"
  THEN SUBSET Keys \ {{}}
  ELSE SUBSET (Keys \ issued) \ {{}}

Commit(w, o) ==
  /\ Fenced(w)
  /\ o \in Outcomes
  /\ o = "cancelled" => (cancelReq \/ Fault = "cancel_without_request")
  /\ LET s == Stored(o) IN
     /\ status' = s
     /\ termSnap' = NextSnap(s)
     /\ commits' = [commits EXCEPT ![attempt[w]] = @ + 1]
     /\ attempt' = [attempt EXCEPT ![w] = 0]
     /\ exists' = (exists \/ Fault = "commit_after_expiry")
     /\ IF s = "input_required"
        THEN \E k \in NewKeys :
               /\ outstanding' = k
               /\ issued' = issued \cup k
               /\ rounds' = rounds + 1
        ELSE UNCHANGED <<outstanding, issued, rounds>>
  /\ UNCHANGED <<call, optIn, gone, gen, answered, cancelReq, cancelEver,
                 foreignEffect>>

Authorized(p) == p = Owner \/ Fault = "skip_owner_check"

\* tasks/update. Keys that are not outstanding are ignored. A partial set
\* keeps the task input_required; the last answer starts a new generation.
Update(p, r) ==
  /\ exists
  /\ status = "input_required"
  /\ Authorized(p)
  /\ r \in SUBSET Keys \ {{}}
  /\ LET acc == IF Fault = "accept_unissued_key" THEN r ELSE r \cap outstanding
         left == outstanding \ acc
     IN
     /\ acc # {}
     /\ left = {} => gen < MaxGen
     /\ answered' = answered \cup acc
     /\ outstanding' = left
     /\ IF left = {}
        THEN /\ status' = "working"
             /\ gen' = gen + 1
        ELSE UNCHANGED <<status, gen>>
  /\ foreignEffect' = (foreignEffect \/ p # Owner)
  /\ UNCHANGED <<call, optIn, exists, gone, issued, cancelReq, attempt,
                 commits, cancelEver, termSnap, rounds>>

\* tasks/cancel. Waiting tasks cancel at once; running ones record intent.
\* A terminal task only acknowledges.
Cancel(p) ==
  /\ exists
  /\ Authorized(p)
  /\ \/ /\ status = "input_required"
        /\ status' = "cancelled"
        /\ outstanding' = {}
        /\ termSnap' = NextSnap("cancelled")
        /\ UNCHANGED cancelReq
     \/ /\ status = "working"
        /\ cancelReq' = TRUE
        /\ UNCHANGED <<status, outstanding, termSnap>>
     \/ /\ status \in Terminal
        /\ Fault = "cancel_overwrites_terminal"
        /\ status # "cancelled"
        /\ status' = "cancelled"
        /\ UNCHANGED <<cancelReq, outstanding, termSnap>>
  /\ cancelEver' = TRUE
  /\ foreignEffect' = (foreignEffect \/ p # Owner)
  /\ UNCHANGED <<call, optIn, exists, gone, gen, answered, issued, attempt,
                 commits, rounds>>

\* The server may discard the task once its TTL has elapsed.
Expire ==
  /\ exists
  /\ exists' = FALSE
  /\ gone' = TRUE
  /\ UNCHANGED <<call, optIn, status, gen, outstanding, answered, issued,
                 cancelReq, attempt, History>>

Next ==
  \/ \E o \in BOOLEAN : Call(o)
  \/ Create \/ RespondTask \/ RespondEarly \/ RunSync \/ Expire
  \/ \E w \in Workers : Claim(w) \/ Crash(w) \/ \E o \in Outcomes : Commit(w, o)
  \/ \E p \in Principals : Cancel(p) \/ \E r \in SUBSET Keys : Update(p, r)

Spec == Init /\ [][Next]_vars

-----------------------------------------------------------------------------
(* Safety invariants *)

\* A task exists only for a call that declared the extension.
OptInRequired == (exists \/ gone) => optIn

\* When the client holds a task result, tasks/get resolves (or the TTL ran out).
DurableBeforeResponse == call = "task" => (exists \/ gone)

\* The first terminal status never changes.
TerminalStable == termSnap # "none" => (status = termSnap \/ gone)

\* At most one attempt of each generation commits.
CommitOncePerGen == \A g \in 1..MaxGen : commits[g] <= 1

\* Cancelled is reached only through an accepted tasks/cancel.
CancelledOnlyIfRequested == status = "cancelled" => cancelEver

\* An input key is never outstanding again after it was answered.
KeysFresh == outstanding \cap answered = {}

\* tasks/update only answers keys that the server issued.
AnsweredWereIssued == answered \subseteq issued

\* A discarded task is never recreated.
NoResurrection == gone => ~exists

\* Requests from a non-owner never change the task.
OwnerOnly == ~foreignEffect

\* input_required always carries requests; other statuses carry none.
RequestsMatchStatus ==
  /\ (exists /\ status = "input_required") => outstanding # {}
  /\ status # "input_required" => outstanding = {}

\* A recorded cancel intent is never parked behind an input request.
CancelNotParked == (exists /\ cancelReq) => status # "input_required"

-----------------------------------------------------------------------------
(* Reachability witnesses: each must be violated to prove the path exists. *)

NoCompletionAfterInput == ~(status = "completed" /\ rounds >= 2)
NoCompletionAfterCancel == ~(status = "completed" /\ cancelEver)
NoDuplicateAttempt ==
  ~(\E v, w \in Workers : v # w /\ attempt[v] # 0 /\ attempt[v] = attempt[w])
NoExpiryWhileRunning == ~(gone /\ \E w \in Workers : attempt[w] # 0)
NoPartialAnswer == ~(status = "input_required" /\ answered \cap issued # {} /\ outstanding # {} /\ rounds = 1)

=============================================================================
