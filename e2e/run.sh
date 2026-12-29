#!/bin/sh
# Runs inside the end-to-end image, from muxsy's source.
#   run.sh suite [go test arguments]   the end-to-end tests
#   run.sh multiplexers                the multiplexer matrix: each backend's
#     checks against its real multiplexer, then the tests that run on each, for
#     those $MUXSY_E2E_MULTIPLEXERS names
set -eu
mode=$1
shift

build() {
	built=$(mktemp -d)
	(cd e2e && go run ./build "$built")
}

case "$mode" in
suite)
	build
	cd e2e
	if [ $# -gt 0 ]; then
		MUXSY_E2E_BUILT=$built exec go test -count=1 -parallel 10 "$@"
	fi
	# The client without its bundled readers is another build of muxsy, whose
	# tests share the machine with the last of the suite's.
	tests=$(sed -n 's/^func \(Test[A-Za-z0-9_]*\)(.*/\1/p' web/files_test.go web/changes_test.go web/annotations_test.go web/unbundled_test.go | paste -sd '|' -)
	log=$(mktemp)
	(
		status=0
		MUXSY_E2E_UNBUNDLED=1 GOFLAGS=-tags=muxsy_unbundled go test -count=1 -parallel 4 -run "^($tests)\$" ./web >"$log" 2>&1 || status=$?
		echo "$status" >"$log.status"
	) &
	status=0
	MUXSY_E2E_BUILT=$built go test -count=1 -p 4 -parallel 10 ./... || status=$?
	wait
	sed 's/^ok .*/& (unbundled client)/' "$log"
	[ "$status" -eq 0 ] && [ "$(cat "$log.status")" -eq 0 ]
	;;
multiplexers)
	: "${MUXSY_E2E_MULTIPLEXERS:=tmux,zellij,wezterm}"
	export MUXSY_E2E_MULTIPLEXERS
	for multiplexer in $(echo "$MUXSY_E2E_MULTIPLEXERS" | tr ',' ' '); do
		case "$multiplexer" in
		# tmux's own unit tests run with make test; here only the shared checks.
		tmux) go test -count=1 -run 'KeepsTheMultiplexerContract|TerminalsAreDrivenReadAndLaidOut' ./internal/mux/tmux/ ;;
		*) go test -count=1 "./internal/mux/$multiplexer/" ;;
		esac
	done
	build
	cd e2e
	MUXSY_E2E_BUILT=$built go test -count=1 -parallel 10 ./multiplexers/
	;;
esac
