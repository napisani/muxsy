--------------------------- MODULE AgentObservation ---------------------------

CONSTANT MatchReportVersion

VARIABLES latestReport, finding, trackedState

vars == <<latestReport, finding, trackedState>>

Init ==
    /\ latestReport = 1
    /\ finding = "None"
    /\ trackedState = "Working"

ReadFinding ==
    /\ latestReport = 1
    /\ finding = "None"
    /\ finding' \in {"Settled", "Exited"}
    /\ UNCHANGED <<latestReport, trackedState>>

NewReport ==
    /\ latestReport = 1
    /\ latestReport' = 2
    /\ trackedState' = "Working"
    /\ UNCHANGED finding

ApplyFinding ==
    /\ finding \in {"Settled", "Exited"}
    /\ finding' = "Applied"
    /\ trackedState' = IF MatchReportVersion /\ latestReport # 1 THEN trackedState ELSE finding
    /\ UNCHANGED latestReport

Next == ReadFinding \/ NewReport \/ ApplyFinding
Spec == Init /\ [][Next]_vars

NewReportStands == latestReport = 2 => trackedState = "Working"

=============================================================================
