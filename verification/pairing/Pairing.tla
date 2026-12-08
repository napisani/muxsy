-------------------------------- MODULE Pairing --------------------------------
\* A paired host or browser asks for a ticket (serveTicket: Verify, then
\* NewTicket), spends it to open a connection (SpendTicket, then
\* connections.track), while a person revokes the pairing
\* (connections.revoke runs Pairings.Revoke and cancels the open ones).

CONSTANT TrackUnderLock

VARIABLES paired, verified, ticket, conn

vars == <<paired, verified, ticket, conn>>

Init ==
    /\ paired = TRUE
    /\ verified = FALSE
    /\ ticket = FALSE
    /\ conn = "None"

\* serveTicket: Verify finds the token's pairing...
VerifyToken ==
    /\ paired
    /\ ~verified
    /\ verified' = TRUE
    /\ UNCHANGED <<paired, ticket, conn>>

\* ...then NewTicket mints one for it, without looking again.
MintTicket ==
    /\ verified
    /\ ~ticket
    /\ conn = "None"
    /\ ticket' = TRUE
    /\ UNCHANGED <<paired, verified, conn>>

\* SpendTicket: once, and only while the pairing stands.
SpendTicket ==
    /\ ticket
    /\ ticket' = FALSE
    /\ conn' = IF paired THEN "Spent" ELSE "Denied"
    /\ UNCHANGED <<paired, verified>>

\* connections.track: under c.mu, Paired then record the connection; or,
\* without the lock, the two as separate steps.
Track ==
    /\ conn = "Spent"
    /\ IF TrackUnderLock
       THEN conn' = IF paired THEN "Open" ELSE "Denied"
       ELSE conn' = IF paired THEN "Checked" ELSE "Denied"
    /\ UNCHANGED <<paired, verified, ticket>>

Register ==
    /\ conn = "Checked"
    /\ conn' = "Open"
    /\ UNCHANGED <<paired, verified, ticket>>

\* connections.revoke: under c.mu, remove the pairing and cancel its open
\* connections.
Revoke ==
    /\ paired
    /\ paired' = FALSE
    /\ conn' = IF conn = "Open" THEN "Closed" ELSE conn
    /\ UNCHANGED <<verified, ticket>>

Next ==
    \/ VerifyToken
    \/ MintTicket
    \/ SpendTicket
    \/ Track
    \/ Register
    \/ Revoke

Spec == Init /\ [][Next]_vars

\* A revoked pairing has no open connection, and none opens later (ADR 0005).
NoConnectionAfterRevoke == ~paired => conn # "Open"

=============================================================================
