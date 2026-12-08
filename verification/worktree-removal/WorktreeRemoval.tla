--------------------------- MODULE WorktreeRemoval ----------------------------
\* One worktree removal (worktrees.Manager.remove, then discard), a daemon
\* restart (Reconcile -> resumeRemoval), and a person who may open sessions
\* in the checkout or edit it while it is at its path. The caller asked to
\* keep the line; the repo's on_remove_line says delete.
\*
\* MoveFirst is Git.Remove as it is: move the checkout aside, check the moved
\* copy for changes and, through stillFree, for sessions, then put it back
\* or delete it. Without it, Git.Remove checks for changes at the path and
\* then moves and deletes, as before the fix.

CONSTANTS SafeRecovery, MoveFirst

Ids == {"s1", "s2"}

VARIABLES phase, sessions, users, checkout, dirty, lineExists, recovering,
          recoveredOverLive, deletedUnderSession, lostEdits

vars == <<phase, sessions, users, checkout, dirty, lineExists, recovering,
          recoveredOverLive, deletedUnderSession, lostEdits>>

Init ==
    /\ phase = "Ready"
    /\ sessions = {"s1"}
    /\ users = {}
    /\ checkout = "Path"
    /\ dirty = FALSE
    /\ lineExists = TRUE
    /\ recovering = FALSE
    /\ recoveredOverLive = FALSE
    /\ deletedUnderSession = FALSE
    /\ lostEdits = FALSE

Unchanged(v) == UNCHANGED v

\* remove: VCS.Changes before anything else; a dirty checkout is kept.
CheckChanges ==
    /\ phase = "Ready"
    /\ phase' = IF dirty THEN "Kept" ELSE "Marking"
    /\ Unchanged(<<sessions, users, checkout, dirty, lineExists, recovering, recoveredOverLive, deletedUnderSession, lostEdits>>)

\* remove: setState(Removing), one store write.
MarkRemoving ==
    /\ phase = "Marking"
    /\ phase' = "ReadUsers"
    /\ Unchanged(<<sessions, users, checkout, dirty, lineExists, recovering, recoveredOverLive, deletedUnderSession, lostEdits>>)

\* closeSessions: panes() reads the users once...
ReadUsers ==
    /\ phase = "ReadUsers"
    /\ users' = sessions
    /\ phase' = "CloseUsers"
    /\ Unchanged(<<sessions, checkout, dirty, lineExists, recovering, recoveredOverLive, deletedUnderSession, lostEdits>>)

\* ...then removes those sessions.
CloseUsers ==
    /\ phase = "CloseUsers"
    /\ sessions' = sessions \ users
    /\ phase' = "Teardown"
    /\ Unchanged(<<users, checkout, dirty, lineExists, recovering, recoveredOverLive, deletedUnderSession, lostEdits>>)

\* discard: the removing hook and the teardown commands, which may take
\* minutes. Git.Remove then prunes a checkout already gone from its path.
Teardown ==
    /\ phase = "Teardown"
    /\ phase' = IF checkout # "Path" THEN "LinePolicy" ELSE IF MoveFirst THEN "MoveAside" ELSE "GitCheck"
    /\ Unchanged(<<sessions, users, checkout, dirty, lineExists, recovering, recoveredOverLive, deletedUnderSession, lostEdits>>)

\* Git.Remove: os.Rename moves the checkout aside; nothing reaches it by
\* its path any more.
MoveAside ==
    /\ phase = "MoveAside"
    /\ checkout' = "Aside"
    /\ phase' = "CheckMoved"
    /\ Unchanged(<<sessions, users, dirty, lineExists, recovering, recoveredOverLive, deletedUnderSession, lostEdits>>)

\* Git.Remove: Changes on the moved copy, then stillFree reads the sessions
\* by either path; a refusal renames it back and keeps the worktree.
CheckMoved ==
    /\ phase = "CheckMoved"
    /\ IF dirty \/ sessions # {}
       THEN /\ checkout' = "Path"
            /\ phase' = "Kept"
       ELSE /\ phase' = "Delete"
            /\ UNCHANGED checkout
    /\ Unchanged(<<sessions, users, dirty, lineExists, recovering, recoveredOverLive, deletedUnderSession, lostEdits>>)

\* Before the fix: Changes at the path, then the move and delete.
GitCheck ==
    /\ phase = "GitCheck"
    /\ phase' = IF dirty THEN "Kept" ELSE "Delete"
    /\ Unchanged(<<sessions, users, checkout, dirty, lineExists, recovering, recoveredOverLive, deletedUnderSession, lostEdits>>)

\* Git.Remove: prune git's record and delete the copy in the background.
Delete ==
    /\ phase = "Delete"
    /\ checkout' = "Gone"
    /\ deletedUnderSession' = (deletedUnderSession \/ sessions # {})
    /\ lostEdits' = (lostEdits \/ dirty)
    /\ phase' = "LinePolicy"
    /\ Unchanged(<<sessions, users, dirty, lineExists, recovering, recoveredOverLive>>)

\* discard: DeleteLine under the request's policy, or the repo's without one.
ApplyLinePolicy ==
    /\ phase = "LinePolicy"
    /\ lineExists' = (lineExists /\ (~recovering \/ SafeRecovery))
    /\ phase' = "Done"
    /\ Unchanged(<<sessions, users, checkout, dirty, recovering, recoveredOverLive, deletedUnderSession, lostEdits>>)

\* A person opens a session in, or edits, the checkout at its path. A
\* session already open stays in the copy wherever it moves.
OpenSession ==
    /\ checkout = "Path"
    /\ \E id \in Ids \ sessions : sessions' = sessions \cup {id}
    /\ Unchanged(<<phase, users, checkout, dirty, lineExists, recovering, recoveredOverLive, deletedUnderSession, lostEdits>>)

Edit ==
    /\ checkout = "Path"
    /\ ~dirty
    /\ dirty' = TRUE
    /\ Unchanged(<<phase, sessions, users, checkout, lineExists, recovering, recoveredOverLive, deletedUnderSession, lostEdits>>)

\* The record stays removing; tmux sessions and a moved copy outlive the
\* daemon.
Crash ==
    /\ phase \in {"ReadUsers", "CloseUsers", "Teardown", "MoveAside", "CheckMoved", "GitCheck", "Delete", "LinePolicy"}
    /\ phase' = "Down"
    /\ Unchanged(<<sessions, users, checkout, dirty, lineExists, recovering, recoveredOverLive, deletedUnderSession, lostEdits>>)

\* resumeRemoval: reads the users at the path, keeps a used checkout, else
\* discards with the line kept. It finds none in a copy moved aside.
Recover ==
    /\ phase = "Down"
    /\ LET seen == IF checkout = "Path" THEN sessions ELSE {}
       IN IF SafeRecovery /\ seen # {}
          THEN /\ phase' = "Kept"
               /\ UNCHANGED recoveredOverLive
          ELSE /\ phase' = "Teardown"
               /\ recoveredOverLive' = (recoveredOverLive \/ seen # {})
    /\ recovering' = TRUE
    /\ Unchanged(<<sessions, users, checkout, dirty, lineExists, deletedUnderSession, lostEdits>>)

Next ==
    \/ CheckChanges
    \/ MarkRemoving
    \/ ReadUsers
    \/ CloseUsers
    \/ Teardown
    \/ MoveAside
    \/ CheckMoved
    \/ GitCheck
    \/ Delete
    \/ ApplyLinePolicy
    \/ OpenSession
    \/ Edit
    \/ Crash
    \/ Recover

Spec == Init /\ [][Next]_vars

\* The line the caller asked to keep stays.
KeepRequestedLine == lineExists
\* A restart never resumes a removal over a session that uses the checkout.
RecoveryRespectsLiveSessions == ~recoveredOverLive
\* A checkout is never deleted while a session uses it.
NoDeleteUnderSession == ~deletedUnderSession
\* A checkout with uncommitted edits is never deleted without force.
NoLostEdits == ~lostEdits

=============================================================================
