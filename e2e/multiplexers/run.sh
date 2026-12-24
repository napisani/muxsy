#!/bin/sh
# Runs inside the multiplexers image, from muxsy's source: each backend's
# checks against its real multiplexer, then the end-to-end matrix, for the
# multiplexers $MUXSY_E2E_MULTIPLEXERS names.
set -eu
: "${MUXSY_E2E_MULTIPLEXERS:=tmux,zellij,wezterm}"
export MUXSY_E2E_MULTIPLEXERS
for multiplexer in $(echo "$MUXSY_E2E_MULTIPLEXERS" | tr ',' ' '); do
	case "$multiplexer" in
	# tmux's own unit tests run with make test; here only the shared checks.
	tmux) go test -count=1 -run 'KeepsTheMultiplexerContract|TerminalsAreDrivenReadAndLaidOut' ./internal/mux/tmux/ ;;
	*) go test -count=1 "./internal/mux/$multiplexer/" ;;
	esac
done
cd e2e
go test -count=1 "$@" ./multiplexers/
