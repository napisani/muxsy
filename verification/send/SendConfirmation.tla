--------------------------- MODULE SendConfirmation ---------------------------
EXTENDS Naturals

\* ReleaseAfterTurn lets a held second Send go once the agent has ended a turn
\* since the first; ReleaseOnRest counts a rest with no start report as one.
\* PersonDismisses lets a person release it with no report at all.
CONSTANTS ReportNamesSend, HoldAfterTimeout, ReleaseAfterTurn, ReleaseOnRest,
          PersonDismisses

VARIABLES step, secondRan, reported, starts, baseline, submitted, ended

vars == <<step, secondRan, reported, starts, baseline, submitted, ended>>

Init ==
    /\ step = "WaitingForFirst"
    /\ secondRan = FALSE
    /\ reported = "None"
    /\ starts = 0
    /\ baseline = 0
    /\ submitted = FALSE
    /\ ended = FALSE

TimeoutFirst ==
    /\ step = "WaitingForFirst"
    /\ step' = "FirstIndeterminate"
    /\ UNCHANGED <<secondRan, reported, starts, baseline, submitted, ended>>

HoldSecond ==
    /\ step = "FirstIndeterminate"
    /\ HoldAfterTimeout
    /\ step' = "Held"
    /\ UNCHANGED <<secondRan, reported, starts, baseline, submitted, ended>>

TrySecond ==
    /\ step = "FirstIndeterminate"
    /\ ~HoldAfterTimeout
    /\ step' = "WaitingForSecond"
    /\ secondRan' \in BOOLEAN
    /\ baseline' = starts
    /\ UNCHANGED <<reported, starts, submitted, ended>>

ReportStart ==
    /\ step \in {"WaitingForSecond", "Held"}
    /\ reported = "None"
    /\ reported' \in (IF secondRan THEN {"First", "Second"} ELSE {"First"})
    /\ starts' = starts + 1
    /\ UNCHANGED <<step, secondRan, baseline, submitted, ended>>

\* The agent comes to rest while the second Send is held.
EndTurn ==
    /\ step = "Held"
    /\ ~ended
    /\ (reported # "None" \/ ReleaseOnRest)
    /\ ended' = TRUE
    /\ UNCHANGED <<step, secondRan, reported, starts, baseline, submitted>>

ReleaseSecond ==
    /\ step = "Held"
    /\ ReleaseAfterTurn
    /\ ended
    /\ step' = "WaitingForSecond"
    /\ secondRan' \in BOOLEAN
    /\ baseline' = starts
    /\ UNCHANGED <<reported, starts, submitted, ended>>

Dismiss ==
    /\ step = "Held"
    /\ PersonDismisses
    /\ step' = "WaitingForSecond"
    /\ secondRan' \in BOOLEAN
    /\ baseline' = starts
    /\ UNCHANGED <<reported, starts, submitted, ended>>

\* After the first Send's report, only the second's own can follow.
ReportSecondStart ==
    /\ step = "WaitingForSecond"
    /\ secondRan
    /\ reported = "First"
    /\ reported' = "Second"
    /\ starts' = starts + 1
    /\ UNCHANGED <<step, secondRan, baseline, submitted, ended>>

ConfirmSecond ==
    /\ step = "WaitingForSecond"
    /\ starts > baseline
    /\ (~ReportNamesSend \/ reported = "Second")
    /\ submitted' = TRUE
    /\ step' = "Done"
    /\ UNCHANGED <<secondRan, reported, starts, baseline, ended>>

Next ==
    \/ TimeoutFirst \/ HoldSecond \/ TrySecond \/ ReportStart
    \/ EndTurn \/ ReleaseSecond \/ Dismiss \/ ReportSecondStart \/ ConfirmSecond
Spec == Init /\ [][Next]_vars

SubmissionNeedsItsOwnReport == submitted => secondRan /\ reported = "Second"

=============================================================================
