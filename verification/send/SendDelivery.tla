----------------------------- MODULE SendDelivery -----------------------------
\* One Send to one pane (delivery.Deliverer: hold, typeIn, Restore), a daemon
\* that may crash, and a person typing in the agent's composer. A key the
\* person types reaches the agent first and shows on screen only once the
\* agent draws it.
\*
\* Guarded is a multiplexer with guarded writes (tmux): the final screen
\* check and the paste are one step of the multiplexer (WriteIfShown).
\* Without it (Rex) they are two calls. RetrySubmitting requeues a Send a
\* crash left submitting, as Restore must not. RemovalChecked is save refusing
\* to move a Send a person removed after its worker picked it up.
EXTENDS Naturals

CONSTANTS RetrySubmitting, Guarded, RemovalChecked

VARIABLES row, worker, composer, unshown, pastes, pastedOverDraft, pastedOverShownDraft, removed

vars == <<row, worker, composer, unshown, pastes, pastedOverDraft, pastedOverShownDraft, removed>>

Init ==
    /\ row = "Queued"
    /\ worker = "Check"
    /\ composer = "Empty"
    /\ unshown = FALSE
    /\ pastes = 0
    /\ pastedOverDraft = FALSE
    /\ pastedOverShownDraft = FALSE
    /\ removed = FALSE

\* hold: the screen shows an empty composer.
ObserveEmpty ==
    /\ worker = "Check"
    /\ row \in {"Queued", "Held"}
    /\ composer = "Empty"
    /\ worker' = "Save"
    /\ UNCHANGED <<row, composer, unshown, pastes, pastedOverDraft, pastedOverShownDraft>>

\* typeIn: save Submitting before anything reaches the pane.
SaveSubmitting ==
    /\ worker = "Save"
    /\ IF removed /\ RemovalChecked
       THEN /\ worker' = "Done"
            /\ UNCHANGED row
       ELSE /\ row' = "Submitting"
            /\ worker' = "Recheck"
    /\ UNCHANGED <<composer, unshown, pastes, pastedOverDraft, pastedOverShownDraft>>

\* Remove: a person takes a waiting Send off the queue, in one ledger update.
Remove ==
    /\ row \in {"Queued", "Held"}
    /\ row' = "Removed"
    /\ removed' = TRUE
    /\ UNCHANGED <<worker, composer, unshown, pastes, pastedOverDraft, pastedOverShownDraft>>

\* A person types a key: the agent has it, the screen does not show it yet.
TypeKey ==
    /\ composer = "Empty"
    /\ ~unshown
    /\ unshown' = TRUE
    /\ UNCHANGED <<row, worker, composer, pastes, pastedOverDraft, pastedOverShownDraft>>

\* The agent draws the key in its composer.
DrawKey ==
    /\ unshown
    /\ unshown' = FALSE
    /\ composer' = "Draft"
    /\ UNCHANGED <<row, worker, pastes, pastedOverDraft, pastedOverShownDraft>>

\* The person clears the composer.
Clear ==
    /\ composer # "Empty"
    /\ ~unshown
    /\ composer' = "Empty"
    /\ UNCHANGED <<row, worker, unshown, pastes, pastedOverDraft, pastedOverShownDraft>>

\* The paste lands after any key the agent already has.
PasteNow ==
    /\ worker' = "Enter"
    /\ composer' = IF composer = "Empty" /\ ~unshown THEN "SendText" ELSE "Mixed"
    /\ unshown' = FALSE
    /\ pastedOverDraft' = (pastedOverDraft \/ composer # "Empty" \/ unshown)
    /\ pastedOverShownDraft' = (pastedOverShownDraft \/ composer # "Empty")
    \* Two pastes suffice to break at-most-once, even across unbounded restarts.
    /\ pastes' = IF pastes < 2 THEN pastes + 1 ELSE pastes
    /\ UNCHANGED row

\* typeIn: hold reads the screen again; with Guarded the multiplexer pastes
\* in the same step, only onto that screen.
Recheck ==
    /\ worker = "Recheck"
    /\ IF composer # "Empty"
       THEN /\ worker' = "Hold"
            /\ UNCHANGED <<row, composer, unshown, pastes, pastedOverDraft, pastedOverShownDraft>>
       ELSE IF Guarded
            THEN PasteNow
            ELSE /\ worker' = "Paste"
                 /\ UNCHANGED <<row, composer, unshown, pastes, pastedOverDraft, pastedOverShownDraft>>

\* Without Guarded: Backend.Paste, a call of its own.
Paste ==
    /\ worker = "Paste"
    /\ PasteNow

SaveHeld ==
    /\ worker = "Hold"
    /\ row' = "Held"
    /\ worker' = "Check"
    /\ UNCHANGED <<composer, unshown, pastes, pastedOverDraft, pastedOverShownDraft>>

PressEnter ==
    /\ worker = "Enter"
    /\ worker' = "Confirm"
    /\ composer' = "Empty"
    /\ UNCHANGED <<row, unshown, pastes, pastedOverDraft, pastedOverShownDraft>>

SaveOutcome ==
    /\ worker = "Confirm"
    /\ row' \in {"Submitted", "Indeterminate"}
    /\ worker' = "Done"
    /\ UNCHANGED <<composer, unshown, pastes, pastedOverDraft, pastedOverShownDraft>>

Crash ==
    /\ worker \in {"Check", "Save", "Recheck", "Hold", "Paste", "Enter", "Confirm"}
    /\ worker' = "Down"
    /\ UNCHANGED <<row, composer, unshown, pastes, pastedOverDraft, pastedOverShownDraft>>

\* Restore: submitting becomes indeterminate, held is queued again.
Recover ==
    /\ worker = "Down"
    /\ IF row = "Removed"
       THEN /\ worker' = "Done"
            /\ UNCHANGED row
       ELSE IF row \in {"Queued", "Held"} \/ RetrySubmitting
       THEN /\ row' = "Queued"
            /\ worker' = "Check"
       ELSE /\ row' = "Indeterminate"
            /\ worker' = "Done"
    /\ UNCHANGED <<composer, unshown, pastes, pastedOverDraft, pastedOverShownDraft>>

Step ==
    \/ ObserveEmpty
    \/ SaveSubmitting
    \/ TypeKey
    \/ DrawKey
    \/ Clear
    \/ Recheck
    \/ Paste
    \/ SaveHeld
    \/ PressEnter
    \/ SaveOutcome
    \/ Crash
    \/ Recover

Next ==
    \/ Step /\ UNCHANGED removed
    \/ Remove

Spec == Init /\ [][Next]_vars

NoDuplicatePaste == pastes <= 1
\* Nothing of a Send a person removed is ever typed.
NoRemovedPaste == removed => pastes = 0
\* A Send never lands in a draft the screen shows.
NoPasteOverShownDraft == ~pastedOverShownDraft
\* A Send never lands in a draft at all, drawn or not.
NoPasteOverDraft == ~pastedOverDraft

=============================================================================
