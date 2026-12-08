// Package process answers whether one process runs inside another's tree,
// which is how muxsy ties a report or a socket to the pane it claims.
package process

import "slices"

// maxDepth bounds a walk up the tree; real trees under a pane are shallow.
const maxDepth = 64

// Descends reports whether pid is root or runs below it. A process that
// exits mid-walk does not descend.
func Descends(pid, root int) bool {
	return slices.Contains(Ancestry(pid), root)
}

// Ancestry is pid and the processes above it, nearest first, as far as
// they can be read.
func Ancestry(pid int) []int {
	var chain []int
	for range maxDepth {
		if pid <= 0 {
			break
		}
		chain = append(chain, pid)
		if pid == 1 {
			break
		}
		parent, err := Parent(pid)
		if err != nil {
			break
		}
		pid = parent
	}
	return chain
}
