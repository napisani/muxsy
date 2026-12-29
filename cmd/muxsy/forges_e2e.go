//go:build muxsy_e2e

package main

import (
	"os"

	"github.com/napisani/muxsy/internal/forge"
	"github.com/napisani/muxsy/internal/forge/forgetest"
)

func testForges() forge.Set { return forge.Set{forgetest.File(os.Getenv("MUXSY_E2E_FORGE"))} }
