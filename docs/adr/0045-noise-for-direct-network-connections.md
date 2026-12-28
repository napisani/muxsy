# Noise for direct network connections

A phone on the same LAN must pair by scanning a link, without installing
a CA, accepting a browser exception or contacting a public service. The
threat is passive recording, including capture of reusable credentials.

Serve the page and hello over HTTP. Require Noise NN on a fresh WebSocket
for every direct exchange, including pairing, tickets, RPC and terminal
streams. Use the same [record format](../api.md#direct-network-transport-40)
in Go and the shared browser client. Keep the Unix socket private and the
peer HTTP endpoints restricted to loopback and peer credentials for SSH
forwarding. Preserve the existing ticket and revocation checks.

This supersedes the plaintext LAN exchanges in ADR 0029 and the browser
terminal upgrade in ADR 0030. A 3.x client would send credentials before a
server could reject them, so update clients and daemons together. Do not
fall back to those exchanges on a failed handshake.

NN needs no persistent keys, but neither authenticates the daemon nor
prevents replacing the HTTP page. Use only trusted networks. Pinning a
public key in the QR would not authenticate the JavaScript that reads it.
Self-signed TLS would require a browser trust decision. Message encryption
alone would leave session key and nonce management to Muxsy.
