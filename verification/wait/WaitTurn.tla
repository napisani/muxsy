------------------------------ MODULE WaitTurn ------------------------------
EXTENDS Naturals

\* Rule is how waits.go decides a Send's Wait:
\*   "AskingFirst": a question answers before any rest is counted (before the sweep);
\*   "RestsFirst":  any rest since the Send answers reached (the sweep's first fix);
\*   "TurnEnds":    a turn ended since the Send answers reached (current).
CONSTANT Rule

VARIABLES agent, settles, turnsEnded, sendTurnEnded, answer, endedWhenDecided

vars == <<agent, settles, turnsEnded, sendTurnEnded, answer, endedWhenDecided>>

\* The Send is typed while a just-spawned agent has not reported: its
\* baseline counts are zero.
Init ==
    /\ agent = "Unknown"
    /\ settles = 0
    /\ turnsEnded = 0
    /\ sendTurnEnded = FALSE
    /\ answer = "None"
    /\ endedWhenDecided = FALSE

ComeUpReady ==
    /\ agent = "Unknown"
    /\ agent' = "Ready"
    /\ settles' = settles + 1
    /\ UNCHANGED <<turnsEnded, sendTurnEnded, answer, endedWhenDecided>>

StartSendTurn ==
    /\ agent \in {"Unknown", "Ready"}
    /\ agent' = "SendWorking"
    /\ UNCHANGED <<settles, turnsEnded, sendTurnEnded, answer, endedWhenDecided>>

SendTurnAsks ==
    /\ agent = "SendWorking"
    /\ agent' = "SendAsking"
    /\ UNCHANGED <<settles, turnsEnded, sendTurnEnded, answer, endedWhenDecided>>

SendTurnAnswered ==
    /\ agent = "SendAsking"
    /\ agent' = "SendWorking"
    /\ UNCHANGED <<settles, turnsEnded, sendTurnEnded, answer, endedWhenDecided>>

EndSendTurn ==
    /\ agent = "SendWorking"
    /\ agent' = "Settled"
    /\ settles' = settles + 1
    /\ turnsEnded' = turnsEnded + 1
    /\ sendTurnEnded' = TRUE
    /\ UNCHANGED <<answer, endedWhenDecided>>

StartNextTurn ==
    /\ agent = "Settled"
    /\ agent' = "NextWorking"
    /\ UNCHANGED <<settles, turnsEnded, sendTurnEnded, answer, endedWhenDecided>>

NextTurnAsks ==
    /\ agent = "NextWorking"
    /\ agent' = "NextAsking"
    /\ UNCHANGED <<settles, turnsEnded, sendTurnEnded, answer, endedWhenDecided>>

Asking == agent \in {"SendAsking", "NextAsking"}
SettledPast == agent = "Settled" /\ settles > 0

\* A Wait is decided once the Send is submitted: its turn has started.
Decide ==
    /\ answer = "None"
    /\ agent \notin {"Unknown", "Ready"}
    /\ answer' =
        CASE Rule = "AskingFirst" ->
                IF Asking THEN "NeedsInput" ELSE IF SettledPast THEN "Reached" ELSE "Pending"
          [] Rule = "RestsFirst" ->
                IF settles > 0 THEN "Reached" ELSE IF Asking THEN "NeedsInput" ELSE "Pending"
          [] Rule = "TurnEnds" ->
                IF turnsEnded > 0 \/ SettledPast THEN "Reached" ELSE IF Asking THEN "NeedsInput" ELSE "Pending"
    /\ endedWhenDecided' = sendTurnEnded
    /\ UNCHANGED <<agent, settles, turnsEnded, sendTurnEnded>>

AskAgain ==
    /\ answer = "Pending"
    /\ answer' = "None"
    /\ UNCHANGED <<agent, settles, turnsEnded, sendTurnEnded, endedWhenDecided>>

Next ==
    \/ ComeUpReady
    \/ StartSendTurn
    \/ SendTurnAsks
    \/ SendTurnAnswered
    \/ EndSendTurn
    \/ StartNextTurn
    \/ NextTurnAsks
    \/ Decide
    \/ AskAgain

Spec == Init /\ [][Next]_vars

\* Judged when the answer was decided: a Wait's first answer stands.
\* needs_input answers only while the Send's own turn is open.
QuestionIsTheSendsTurn == answer = "NeedsInput" => ~endedWhenDecided
\* reached answers only once the Send's own turn has ended.
ReachedMeansItsTurnEnded == answer = "Reached" => endedWhenDecided

=============================================================================
