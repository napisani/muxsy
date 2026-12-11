---------------------------- MODULE WindowCommands ----------------------------
EXTENDS Naturals, Sequences
CONSTANT Serialized
Streams == {"a", "b"}
VARIABLES holders, pending, manual
vars == <<holders, pending, manual>>
Init == /\ holders = {} /\ pending = [s \in Streams |-> <<>>] /\ manual = FALSE
Drained == \A s \in Streams : pending[s] = <<>>
Issue(s) ==
    /\ (~Serialized \/ Drained) /\ Len(pending[s]) < 2
    /\ IF s \in holders
       THEN /\ holders' = holders \ {s}
            /\ pending' = IF holders' = {} THEN [pending EXCEPT ![s] = Append(@, FALSE)] ELSE pending
       ELSE /\ holders' = holders \cup {s}
            /\ pending' = [pending EXCEPT ![s] = Append(@, TRUE)]
    /\ UNCHANGED manual
Apply(s) ==
    /\ pending[s] # <<>>
    /\ manual' = Head(pending[s])
    /\ pending' = [pending EXCEPT ![s] = Tail(@)]
    /\ UNCHANGED holders
Next == \E s \in Streams : Issue(s) \/ Apply(s)
Spec == Init /\ [][Next]_vars
WindowFollowsHolders == Drained => (manual = (holders # {}))
=============================================================================
