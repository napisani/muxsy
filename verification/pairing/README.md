# Pairing and revocation

[`Pairing.tla`](Pairing.tla) models a ticket minted, spent and tracked as a
connection while the pairing is revoked. Run it with `verify.sh pairing`.

| Configuration | Result |
| --- | --- |
| `Revocation.cfg` | Pass: with the check and the record under one lock, no connection outlives its pairing. |
| `CheckThenRegister.cfg` | Breaks: if the two were separate, a revoke between them leaves an open connection. |

The existing guard test checked revoking and opening one after the other,
and passed with the lock removed. `TestARevocationDuringTheCheckClosesTheConnection`
runs the revoke during the check, and fails without the lock.
