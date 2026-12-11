----------------------------- MODULE TerminalFit -----------------------------
CONSTANT CheckGeneration
Streams == {"a", "b"}
VARIABLES open, wanted, pending, held
vars == <<open, wanted, pending, held>>

Init == /\ open = Streams /\ wanted = {} /\ pending = {} /\ held = {}

\* The daemon delivered a nonzero fit; tmux hasn't returned window facts.
Request(s) == /\ s \in open /\ pending = {}
              /\ pending' = {s} /\ wanted' = wanted \cup {s}
              /\ UNCHANGED <<open, held>>

\* A zero fit supersedes an unanswered request as well as a completed fit.
Release(s) == /\ s \in wanted
              /\ wanted' = wanted \ {s} /\ held' = held \ {s}
              /\ UNCHANGED <<open, pending>>

Disconnect(s) == /\ s \in open /\ open' = open \ {s}
                 /\ wanted' = wanted \ {s} /\ held' = held \ {s}
                 /\ UNCHANGED pending

\* A late reply must not count this stream among the window's holders.
Complete(s) == /\ s \in pending /\ pending' = {}
               /\ held' = IF s \in open /\ (~CheckGeneration \/ s \in wanted)
                          THEN held \cup {s} ELSE held
               /\ UNCHANGED <<open, wanted>>

Next == \E s \in Streams: Request(s) \/ Release(s) \/ Disconnect(s) \/ Complete(s)
Spec == Init /\ [][Next]_vars
OnlyCurrentFitsHold == held \subseteq wanted
=============================================================================
