# DejaVu Sans Mono for Muxsy web

Source: https://github.com/dejavu-fonts/dejavu-fonts/releases/tag/version_2_37

These are the Regular and Bold faces from `dejavu-fonts-ttf-2.37.tar.bz2`,
compressed to WOFF2 without subsetting or patching. See the bundled
[DejaVu license](../../public/font-licenses/dejavu.txt).

| Release TTF | SHA-256 |
| --- | --- |
| `DejaVuSansMono.ttf` | `b4a6c3e4faab8773f4ff761d56451646409f29abedd68f05d38c2df667d3c582` |
| `DejaVuSansMono-Bold.ttf` | `bce60f1b4421acd9ea51ba6623d7024ecbe6817a953e3654df62a5e6bdf8f769` |

To refresh, extract the release archive in a scratch directory and run
`woff2_compress` (1.0.2) on both TTFs in `ttf/`. Copy the results here as
`dejavu-sans-mono-regular.woff2` and `dejavu-sans-mono-bold.woff2`, and copy
the release's `LICENSE` to `web/public/font-licenses/dejavu.txt`. Update the
release tag and hashes above, then run `make web-check` and the Changes
and live terminal browser tests.
