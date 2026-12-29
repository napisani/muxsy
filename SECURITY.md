# Security

Report vulnerabilities privately through [GitHub's vulnerability reporting form](https://github.com/napisani/muxsy/security/advisories/new), not a public issue. Include the Muxsy build (`muxsy --version`), platform, and what happened. Remove pairing links, tokens, prompts, and other private data from anything you attach.

## Network access and trust

- Browser access and inbound federation are off by default. Test the web UI on loopback first. Keep listeners on a trusted network. The browser and direct Go client use Noise NN for pairing, credentials, RPC and terminal messages. SSH protects configured peer links.
- Noise NN protects session content from passive capture, not an active network attacker. The HTTP page, plugin code, daemon hello, addresses, timing and message sizes remain visible. An attacker who can change the page or impersonate the daemon can steal credentials. Use an authenticated network such as Tailscale for untrusted links.
- Stop older browser tabs and update custom clients before upgrading. Revoke and replace any pairing that may already have been captured in plaintext.
- Pair only devices and peers you trust. Treat a paired client as able to see session and agent data and act on sessions within the owning host's policy. A pairing is not a read-only guest link. A browser paired with one host can also type into terminals on every host that one links to.
- Keep pairing URLs and QR codes private. Use `muxsy host pairings` to review access and `muxsy host revoke ID` to remove a pairing. Run those commands on the host that issued it.
- Only mount trusted web builds. Named apps share a browser origin. Trust `.muxsy.lua` only after reviewing the exact file; approved setup and teardown run as your user.

See [host capabilities](docs/configuration.md#host-capabilities) to restrict what a host offers, including setting its MCP tools to read-only or off.
