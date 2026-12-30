//go:build !linux && !ios

package main

func hasTray() bool { return true }
