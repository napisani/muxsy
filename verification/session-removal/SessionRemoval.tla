----------------------------- MODULE SessionRemoval ---------------------------

CONSTANTS RecheckBlock, BlockUnderKillLock

VARIABLES phase, blocked, checkedBlocked, vetoed

vars == <<phase, blocked, checkedBlocked, vetoed>>

Init ==
    /\ phase = "Live"
    /\ blocked = FALSE
    /\ checkedBlocked = FALSE
    /\ vetoed = FALSE

RequestRemoval ==
    /\ phase = "Live"
    /\ ~blocked
    /\ phase' = "Hook"
    /\ UNCHANGED <<blocked, checkedBlocked, vetoed>>

\* Setting remove-blocked: under the removal lock (HoldKills), it cannot
\* fall between a removal's final check and its kill.
SetBlock ==
    /\ phase \in {"Live", "Hook", "Check", "Commit"}
    /\ ~(BlockUnderKillLock /\ phase = "Commit")
    /\ ~blocked
    /\ blocked' = TRUE
    /\ UNCHANGED <<phase, checkedBlocked, vetoed>>

Allow ==
    /\ phase = "Hook"
    /\ phase' = "Check"
    /\ UNCHANGED <<blocked, checkedBlocked, vetoed>>

Veto ==
    /\ phase = "Hook"
    /\ phase' = "Kept"
    /\ vetoed' = TRUE
    /\ UNCHANGED <<blocked, checkedBlocked>>

CheckBeforeKill ==
    /\ phase = "Check"
    /\ phase' = IF RecheckBlock /\ blocked THEN "Kept" ELSE "Commit"
    /\ checkedBlocked' = blocked
    /\ UNCHANGED <<blocked, vetoed>>

Kill ==
    /\ phase = "Commit"
    /\ phase' = "Gone"
    /\ UNCHANGED <<blocked, checkedBlocked, vetoed>>

Next == RequestRemoval \/ SetBlock \/ Allow \/ Veto \/ CheckBeforeKill \/ Kill
Spec == Init /\ [][Next]_vars

ObservedBlockKeepsSession == checkedBlocked => phase # "Gone"
VetoKeepsSession == vetoed => phase # "Gone"
BlockAtKillKeepsSession == blocked => phase # "Gone"

=============================================================================
