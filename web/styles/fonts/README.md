# Muxsy web fonts

The browser loads these Latin WOFF2 files from its own origin. They are
unmodified static faces from the following Fontsource packages:

| Package | Weights | License |
| --- | --- | --- |
| `@fontsource/inter@5.3.2` | 400, 500, 600, 700 | [Inter OFL](../../public/font-licenses/inter.txt) |
| `@fontsource/jetbrains-mono@5.3.1` | 400, 700 | [JetBrains Mono OFL](../../public/font-licenses/jetbrains-mono.txt) |

To refresh a family, run `npm pack --ignore-scripts` with the exact package
and version in a scratch directory. Extract the tarball and copy
`package/files/<family>-latin-<weight>-normal.woff2` here for each weight
listed above. Copy `package/LICENSE` to
`web/public/font-licenses/<family>.txt` and update the version in the table.
Run `make web-check` and the Changes and live terminal browser tests.
