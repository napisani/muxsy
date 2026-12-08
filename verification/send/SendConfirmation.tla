--------------------------- MODULE SendConfirmation ---------------------------
EXTENDS Naturals

CONSTANTS ReportNamesSend, HoldAfterTimeout

VARIABLES step, secondRan, reported, starts, baseline, submitted

vars == <<step, secondRan, reported, starts, baseline, submitted>>

Init ==
    /\ step = "WaitingForFirst"
    /\ secondRan = FALSE
    /\ reported = "None"
    /\ starts = 0
    /\ baseline = 0
    /\ submitted = FALSE

TimeoutFirst ==
    /\ step = "WaitingForFirst"
    /\ step' = "FirstIndeterminate"
    /\ UNCHANGED <<secondRan, reported, starts, baseline, submitted>>

HoldSecond ==
    /\ step = "FirstIndeterminate"
    /\ HoldAfterTimeout
    /\ step' = "Held"
    /\ UNCHANGED <<secondRan, reported, starts, baseline, submitted>>

TrySecond ==
    /\ step = "FirstIndeterminate"
    /\ ~HoldAfterTimeout
    /\ step' = "WaitingForSecond"
    /\ secondRan' \in BOOLEAN
    /\ baseline' = starts
    /\ UNCHANGED <<reported, starts, submitted>>

ReportStart ==
    /\ step \in {"WaitingForSecond", "Held"}
    /\ reported = "None"
    /\ reported' \in (IF secondRan THEN {"First", "Second"} ELSE {"First"})
    /\ starts' = starts + 1
    /\ UNCHANGED <<step, secondRan, baseline, submitted>>

ConfirmSecond ==
    /\ step = "WaitingForSecond"
    /\ starts > baseline
    /\ (~ReportNamesSend \/ reported = "Second")
    /\ submitted' = TRUE
    /\ step' = "Done"
    /\ UNCHANGED <<secondRan, reported, starts, baseline>>

Next == TimeoutFirst \/ HoldSecond \/ TrySecond \/ ReportStart \/ ConfirmSecond
Spec == Init /\ [][Next]_vars

SubmissionNeedsItsOwnReport == submitted => secondRan /\ reported = "Second"

=============================================================================
