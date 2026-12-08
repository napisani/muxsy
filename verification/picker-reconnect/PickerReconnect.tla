---------------------------- MODULE PickerReconnect ----------------------------
EXTENDS Naturals

CONSTANT PublishReconnect

VARIABLES generation, seq, mirror, displayed, phase, paused

vars == <<generation, seq, mirror, displayed, phase, paused>>

Init ==
    /\ generation = 0
    /\ seq = 1
    /\ mirror = <<0, 1>>
    /\ displayed = mirror
    /\ phase = "Connected"
    /\ paused = FALSE

Disconnect ==
    /\ phase = "Connected"
    /\ phase' = "Down"
    /\ UNCHANGED <<generation, seq, mirror, displayed, paused>>

MissUpdate ==
    /\ phase = "Down"
    /\ seq < 3
    /\ seq' = seq + 1
    /\ UNCHANGED <<generation, mirror, displayed, phase, paused>>

Restart ==
    /\ phase = "Down"
    /\ generation = 0
    /\ generation' = 1
    /\ seq' = 1
    /\ UNCHANGED <<mirror, displayed, phase, paused>>

FailedReconnect ==
    /\ phase = "Down"
    /\ ~paused
    /\ paused' = TRUE
    /\ UNCHANGED <<generation, seq, mirror, displayed, phase>>

CanReplay ==
    /\ generation = mirror[1]
    /\ mirror[2] <= seq
    /\ seq - mirror[2] <= 1

Install(path) ==
    /\ phase' = path
    /\ mirror' = <<generation, seq>>
    /\ displayed' = IF PublishReconnect \/ paused THEN mirror' ELSE displayed
    /\ paused' = FALSE
    /\ UNCHANGED <<generation, seq>>

ResumeFromRing ==
    /\ phase = "Down"
    /\ CanReplay
    /\ Install("Replayed")

ReplaceFromSnapshot ==
    /\ phase = "Down"
    /\ ~CanReplay
    /\ Install("Snapshot")

Next ==
    \/ Disconnect
    \/ MissUpdate
    \/ Restart
    \/ FailedReconnect
    \/ ResumeFromRing
    \/ ReplaceFromSnapshot

Spec == Init /\ [][Next]_vars

VisibleAfterReplay == phase = "Replayed" => displayed = mirror
VisibleAfterSnapshot == phase = "Snapshot" => displayed = mirror

=============================================================================
