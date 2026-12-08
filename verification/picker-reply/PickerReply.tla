------------------------------ MODULE PickerReply -----------------------------

CONSTANTS KeepRecipient, AllowLateFailure

VARIABLES selected, editor, draft, failed, saved, misdelivered

vars == <<selected, editor, draft, failed, saved, misdelivered>>

Init ==
    /\ selected = "A"
    /\ editor = "None"
    /\ draft = "None"
    /\ failed = FALSE
    /\ saved = FALSE
    /\ misdelivered = FALSE

OpenReply ==
    /\ editor = "None"
    /\ editor' = selected
    /\ draft' = IF KeepRecipient /\ saved /\ selected = "A" THEN "A" ELSE draft
    /\ saved' = (saved /\ selected # "A")
    /\ UNCHANGED <<selected, failed, misdelivered>>

ChangeSelection ==
    /\ selected' \in {"A", "B"}
    /\ selected' # selected
    /\ UNCHANGED <<editor, draft, failed, saved, misdelivered>>

TypeDraft ==
    /\ editor # "None"
    /\ draft' = editor
    /\ UNCHANGED <<selected, editor, failed, saved, misdelivered>>

FailOldReply ==
    /\ AllowLateFailure
    /\ ~failed
    /\ failed' = TRUE
    /\ draft' = IF draft = "None" /\ (~KeepRecipient \/ editor = "A") THEN "A" ELSE draft
    /\ saved' = (KeepRecipient /\ editor # "A")
    /\ UNCHANGED <<selected, editor, misdelivered>>

Send ==
    /\ editor # "None"
    /\ draft # "None"
    /\ (~KeepRecipient \/ selected = editor)
    /\ misdelivered' = (misdelivered \/ draft # selected)
    /\ editor' = "None"
    /\ draft' = "None"
    /\ UNCHANGED <<selected, failed, saved>>

Next == OpenReply \/ ChangeSelection \/ TypeDraft \/ FailOldReply \/ Send
Spec == Init /\ [][Next]_vars

DraftStaysInItsEditor == editor = "None" \/ draft = "None" \/ draft = editor
SendStaysWithRecipient == ~misdelivered

=============================================================================
