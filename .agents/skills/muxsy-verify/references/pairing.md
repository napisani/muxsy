# Pairing and revocation

Another host or a browser reaches a daemon over the network with a pairing
token: it trades the token for a single-use ticket, then spends the ticket
to open a connection. Revoking the pairing closes its connections at once
(ADR 0005).

## Properties

| Property | In plain words | Harm if broken | Model, config | Status |
| --- | --- | --- | --- | --- |
| `NoConnectionAfterRevoke` | Once a pairing is revoked, none of its connections stays open and none opens later, whatever its tickets and checks were doing. | A revoked host or browser keeps full control. | `pairing/Pairing`, `Revocation` | holds |

## Guards

| Guard in the code | Guard test | Variant that removes it |
| --- | --- | --- |
| `connections.track` checks `Paired` and records the connection under `c.mu`; `connections.revoke` removes the pairing and cancels its connections under the same lock | `TestARevocationDuringTheCheckClosesTheConnection`, `TestAConnectionCannotOpenAfterItsPairingIsRevoked`, `TestRevokingAPairingClosesItsConnections`, `TestRevokingAPairingClosesItsTerminals`, `TestAPeersPaneIsLetGoWhenTheBrowserLeavesOrIsRevoked` | `CheckThenRegister`: the check passes, the revoke runs, the connection is recorded after it and never closed |
| `SpendTicket` spends a ticket once and only while its pairing stands | `TestATicketOpensOneConnectionWhileItsPairingStands` | none: `track` checks again |

## Scope

- One pairing, one ticket, one connection, one revocation from the unix
  socket. The revoking host's own connection, closed after its answer
  (`TestAHostRevokingItsOwnPairingGetsTheAnswerFirst`), is not modeled.
- Not modeled: pairing codes, token hashing, the trusted-network check,
  and what a cancelled connection's in-flight call has already done.

## Coverage

Sync commit: `0b4b44f0`.

| File (under `pub/muxsy/`) | Functions |
| --- | --- |
| `internal/daemon/listen.go` | `serveTicket`, `serveNetworkRPC`, `connections.track`, `untrack`, `revoke`, `revokePairing` |
| `internal/daemon/terminal.go` | the terminal handler's `SpendTicket` and `track` |
| `internal/auth/auth.go` | `Verify`, `NewTicket`, `SpendTicket`, `Paired`, `Revoke` |
