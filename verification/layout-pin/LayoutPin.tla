------------------------------- MODULE LayoutPin ------------------------------
EXTENDS Naturals

CONSTANT IgnoreOldCapture

VARIABLES boot, current, pinned, latestCapture, oldInFlight

vars == <<boot, current, pinned, latestCapture, oldInFlight>>

Init ==
    /\ boot = 1
    /\ current = 1
    /\ pinned = 0
    /\ latestCapture = 1
    /\ oldInFlight = FALSE

BeginOldCapture ==
    /\ boot = 1
    /\ ~oldInFlight
    /\ oldInFlight' = TRUE
    /\ UNCHANGED <<boot, current, pinned, latestCapture>>

Restart ==
    /\ boot = 1
    /\ boot' = 2
    /\ UNCHANGED <<current, pinned, latestCapture, oldInFlight>>

ObserveNewBoot ==
    /\ boot = 2
    /\ current = 1
    /\ current' = 0
    /\ pinned' = 1
    /\ latestCapture' = 2
    /\ UNCHANGED <<boot, oldInFlight>>

SaveNewLayout ==
    /\ boot = 2
    /\ current = 0
    /\ pinned # 0
    /\ current' = 2
    /\ UNCHANGED <<boot, pinned, latestCapture, oldInFlight>>

DeliverOldCapture ==
    /\ oldInFlight
    /\ oldInFlight' = FALSE
    /\ IF IgnoreOldCapture /\ latestCapture > 1
       THEN UNCHANGED <<pinned, current, latestCapture>>
       ELSE /\ pinned' = IF current = 2 THEN current ELSE pinned
            /\ current' = IF current = 2 THEN 0 ELSE current
            /\ latestCapture' = 1
    /\ UNCHANGED boot

Next ==
    \/ BeginOldCapture
    \/ Restart
    \/ ObserveNewBoot
    \/ SaveNewLayout
    \/ DeliverOldCapture

Spec == Init /\ [][Next]_vars

PinBelongsToPreviousBoot == pinned \in {0, 1}

=============================================================================
