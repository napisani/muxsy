------------------------------ MODULE WaitStore -----------------------------

CONSTANT GuardPruning

VARIABLES clock, present, stored, sampled, published, gaveUnstored, lostFresh

vars == <<clock, present, stored, sampled, published, gaveUnstored, lostFresh>>

Init ==
    /\ clock = "DeadlineFresh"
    /\ present = TRUE
    /\ stored = FALSE
    /\ sampled = FALSE
    /\ published = FALSE
    /\ gaveUnstored = FALSE
    /\ lostFresh = FALSE

PassDeadlineWindow ==
    /\ clock = "DeadlineFresh"
    /\ ~stored
    /\ clock' = "DeadlineOld"
    /\ UNCHANGED <<present, stored, sampled, published, gaveUnstored, lostFresh>>

Sample ==
    /\ present
    /\ ~sampled
    /\ ~published
    /\ sampled' = TRUE
    /\ UNCHANGED <<clock, present, stored, published, gaveUnstored, lostFresh>>

Decide ==
    /\ sampled
    /\ sampled' = FALSE
    /\ stored' = present
    /\ published' = (present \/ ~GuardPruning)
    /\ gaveUnstored' = (gaveUnstored \/ (~present /\ ~GuardPruning))
    /\ UNCHANGED <<clock, present, lostFresh>>

Prune ==
    /\ present
    /\ clock = "DeadlineOld"
    /\ (~GuardPruning \/ ~stored)
    /\ present' = FALSE
    /\ stored' = FALSE
    /\ lostFresh' = stored
    /\ UNCHANGED <<clock, sampled, published, gaveUnstored>>

Next ==
    \/ PassDeadlineWindow
    \/ Sample
    \/ Decide
    \/ Prune

Spec == Init /\ [][Next]_vars

OnlySavedAnswers == ~gaveUnstored
FreshAnswerStays == ~lostFresh

=============================================================================
