//go:build ios

package main

import "C"

// WailsIOSMain runs the app. Wails' app delegate calls it once UIKit has
// launched.
//
//export WailsIOSMain
func WailsIOSMain() { main() }
