------------------------------ MODULE AgentInput ------------------------------
\* agent.input (Server.input): a person names the screen they last saw by its
\* hash; the daemon reads the pane (View), refuses a changed screen, else
\* writes the keys. Two people may answer the same dialog. The agent may move
\* to another dialog by itself: it changes first, and draws it after.
\*
\* OneAtATime is the s.inputs lock. Guarded is a multiplexer with guarded
\* writes (tmux): the keys go only onto the screen checked, in one step
\* (WriteIfShown). Without it (Rex) the check and the keys are two calls.

CONSTANTS OneAtATime, AgentMayMove, Guarded

People == {"p1", "p2"}

VARIABLES agent, shown, seen, phase, locked, misplaced, misplacedShown

vars == <<agent, shown, seen, phase, locked, misplaced, misplacedShown>>

Init ==
    /\ agent = "Dialog"
    /\ shown = "Dialog"
    /\ seen = [p \in People |-> "Dialog"]
    /\ phase = [p \in People |-> "Ready"]
    /\ locked = FALSE
    /\ misplaced = FALSE
    /\ misplacedShown = FALSE

Begin(p) ==
    /\ phase[p] = "Ready"
    /\ (~OneAtATime \/ ~locked)
    /\ locked' = (locked \/ OneAtATime)
    /\ phase' = [phase EXCEPT ![p] = "Check"]
    /\ UNCHANGED <<agent, shown, seen, misplaced, misplacedShown>>

\* The keys reach the agent in whatever state it is in, and move it on.
Write(p) ==
    /\ misplaced' = (misplaced \/ agent # seen[p])
    /\ misplacedShown' = (misplacedShown \/ shown # seen[p])
    /\ agent' = "Answered"
    /\ shown' = "Answered"
    /\ phase' = [phase EXCEPT ![p] = "Done"]
    /\ locked' = FALSE
    /\ UNCHANGED seen

\* View, then before.Hash() != params.ScreenHash refuses; with Guarded the
\* multiplexer writes in the same step, only onto that screen.
Check(p) ==
    /\ phase[p] = "Check"
    /\ IF shown # seen[p]
       THEN /\ phase' = [phase EXCEPT ![p] = "Done"]
            /\ locked' = FALSE
            /\ UNCHANGED <<agent, shown, seen, misplaced, misplacedShown>>
       ELSE IF Guarded
            THEN Write(p)
            ELSE /\ phase' = [phase EXCEPT ![p] = "Type"]
                 /\ UNCHANGED <<agent, shown, seen, locked, misplaced, misplacedShown>>

\* Without Guarded: Keys or Type, calls of their own.
Type(p) ==
    /\ phase[p] = "Type"
    /\ Write(p)

\* The agent moves to another dialog, then draws it.
AgentMoves ==
    /\ AgentMayMove
    /\ agent = "Dialog"
    /\ agent' = "Next"
    /\ UNCHANGED <<shown, seen, phase, locked, misplaced, misplacedShown>>

AgentDraws ==
    /\ shown # agent
    /\ shown' = agent
    /\ UNCHANGED <<agent, seen, phase, locked, misplaced, misplacedShown>>

Next ==
    \/ \E p \in People : Begin(p) \/ Check(p) \/ Type(p)
    \/ AgentMoves
    \/ AgentDraws

Spec == Init /\ [][Next]_vars

\* Keys land only on a screen their sender saw, as the pane shows it.
KeysOnlyOnTheShownScreen == ~misplacedShown
\* Keys land only on the dialog their sender saw, drawn or not (ADR 0020).
KeysOnlyOnTheScreenSeen == ~misplaced

=============================================================================
