//go:build muxsy_unbundled

package webui

import "embed"

const buildRoot = "unbundled"

//go:embed all:unbundled
var embedded embed.FS
