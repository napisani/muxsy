-------------------------- MODULE AutomationAdmission --------------------------

CONSTANT MatchCheckedSends

VARIABLES running, sent, pending, checked, checkedPending, outcome

vars == <<running, sent, pending, checked, checkedPending, outcome>>

Init ==
    /\ running = TRUE
    /\ sent = FALSE
    /\ pending = FALSE
    /\ checked = "None"
    /\ checkedPending = FALSE
    /\ outcome = "Undecided"

CheckSends ==
    /\ checked = "None"
    /\ checked' = IF sent THEN "Send" ELSE "Empty"
    /\ checkedPending' = pending
    /\ UNCHANGED <<running, sent, pending, outcome>>

QueueSend ==
    /\ running
    /\ ~sent
    /\ sent' = TRUE
    /\ pending' = TRUE
    /\ UNCHANGED <<running, checked, checkedPending, outcome>>

Deliver ==
    /\ pending
    /\ pending' = FALSE
    /\ UNCHANGED <<running, sent, checked, checkedPending, outcome>>

FinishRun ==
    /\ running
    /\ running' = FALSE
    /\ UNCHANGED <<sent, pending, checked, checkedPending, outcome>>

BeginNext ==
    /\ checked # "None"
    /\ outcome = "Undecided"
    /\ LET changed == MatchCheckedSends /\ sent /\ checked = "Empty"
       IN outcome' = IF running \/ checkedPending \/ changed THEN "Skipped" ELSE "Acted"
    /\ UNCHANGED <<running, sent, pending, checked, checkedPending>>

Next == CheckSends \/ QueueSend \/ Deliver \/ FinishRun \/ BeginNext
Spec == Init /\ [][Next]_vars

NoRunWhilePriorSendPending == outcome = "Acted" => ~pending

=============================================================================
