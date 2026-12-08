--------------------------- MODULE AutomationCause ----------------------------
\* One automation A reacting to agent.settled in its own session, and the
\* cause the daemon gives each rest (Server.causeOf -> Deliverer.CauseOf).
\* A's prompt is a Send recording the agent's counts when it was typed; a
\* person may also type a prompt into the pane, which is no Send. An agent's
\* hooks run as separate processes and may report a rest twice: a late
\* report makes it working, a repeated stop settles it again.
EXTENDS Integers

\* Rule is how CauseOf names the Send behind a rest:
\*   "StartsAware": the latest Send, unless a turn started since its own (current);
\*   "LatestSend":  the latest Send typed before this rest (before the fix);
\*   "ExactCount":  the Send whose recorded rest count is one below it.
CONSTANT Rule

VARIABLES agent, starts, settles, sendStarts, sendSettles, turnBy, extraRest,
          selfTriggered, missedTrigger

vars == <<agent, starts, settles, sendStarts, sendSettles, turnBy, extraRest,
          selfTriggered, missedTrigger>>

Init ==
    /\ agent = "Settled"
    /\ starts = 0
    /\ settles = 0
    /\ sendStarts = -1
    /\ sendSettles = -1
    /\ turnBy = "none"
    /\ extraRest = FALSE
    /\ selfTriggered = FALSE
    /\ missedTrigger = FALSE

\* A's prompt is typed and starts a turn; the Send keeps the counts first.
TypeAutomationPrompt ==
    /\ agent = "Settled"
    /\ sendStarts = -1
    /\ sendStarts' = starts
    /\ sendSettles' = settles
    /\ starts' = starts + 1
    /\ agent' = "Working"
    /\ turnBy' = "A"
    /\ UNCHANGED <<settles, extraRest, selfTriggered, missedTrigger>>

PersonTypesPrompt ==
    /\ agent = "Settled"
    /\ turnBy = "A"
    /\ starts' = starts + 1
    /\ agent' = "Working"
    /\ turnBy' = "person"
    /\ UNCHANGED <<settles, sendStarts, sendSettles, extraRest, selfTriggered, missedTrigger>>

\* The cause CauseOf gives a rest that brings the count to rested.
Cause(rested) ==
    IF sendStarts = -1 THEN "none"
    ELSE CASE Rule = "LatestSend" -> IF sendSettles < rested THEN "A" ELSE "none"
           [] Rule = "ExactCount" -> IF sendSettles + 1 = rested THEN "A" ELSE "none"
           [] Rule = "StartsAware" -> IF sendSettles < rested /\ starts = sendStarts + 1 THEN "A" ELSE "none"

\* A rest triggers A unless A caused it; judge it by who started the turn.
Rest ==
    /\ agent = "Working"
    /\ agent' = "Settled"
    /\ settles' = settles + 1
    /\ LET triggers == Cause(settles + 1) # "A"
       IN /\ selfTriggered' = (selfTriggered \/ (triggers /\ turnBy = "A"))
          /\ missedTrigger' = (missedTrigger \/ (~triggers /\ turnBy = "person"))
    /\ UNCHANGED <<starts, sendStarts, sendSettles, turnBy, extraRest>>

\* A late hook of the turn that just ended makes the agent working again.
LateReport ==
    /\ agent = "Settled"
    /\ turnBy # "none"
    /\ ~extraRest
    /\ agent' = "Working"
    /\ extraRest' = TRUE
    /\ UNCHANGED <<starts, settles, sendStarts, sendSettles, turnBy, selfTriggered, missedTrigger>>

Next ==
    \/ TypeAutomationPrompt
    \/ PersonTypesPrompt
    \/ Rest
    \/ LateReport

Spec == Init /\ [][Next]_vars

\* A turn A's own prompt started never triggers A (ADR 0018).
NoSelfTrigger == ~selfTriggered
\* A turn a person started triggers A like any other turn.
NoMissedTrigger == ~missedTrigger

=============================================================================
