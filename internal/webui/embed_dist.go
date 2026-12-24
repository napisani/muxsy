//go:build !muxsy_unbundled

package webui

import "embed"

const buildRoot = "dist"

//go:embed all:dist
var embedded embed.FS
