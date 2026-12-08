# A pairing grants full control

A host paired with another host's daemon gets one token, and that token can do
everything the local socket can. The only controls are which hosts are paired
(`muxsy host pairings`) and revoking one (`muxsy host revoke`), which closes its
open connections at once. The receiving daemon keeps only each token's hash, and
its network listener accepts connections only from this machine, private
networks and tailnets (`auth.Trusted`).

It matches the local socket, where you are you, and leaves no scopes to explain.
A watch-only dashboard would hold full control; read-only grants wait until
something needs one.

Rejected:
- Read and operate grants.
- Per-method scopes, as t3code has.
