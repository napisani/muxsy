#!/bin/sh
# Runs muxsy's verification: TLA+ models under a pinned TLC, the Go guard
# tests that tie each modeled step to the code, and generated-input checks
# of pure functions. Cases are listed in ./cases, one per line.
#
#   verify.sh [--e2e] [AREA...]    no AREA runs every area
set -eu

here=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
module=$(dirname -- "$here")
e2e=false
areas=""
for arg in "$@"; do
    case "$arg" in
        --e2e) e2e=true ;;
        -*) printf 'usage: %s [--e2e] [AREA...]\n' "$0" >&2; exit 2 ;;
        *) areas="$areas $arg" ;;
    esac
done
known=$(grep -v '^#' "$here/cases" | awk 'NF { print $1 }' | sort -u)
for area in $areas; do
    echo "$known" | grep -qx "$area" || { printf 'no area %s; areas: %s\n' "$area" "$(echo $known)" >&2; exit 2; }
done
wanted() { [ -z "$areas" ] || case " $areas " in *" $1 "*) true ;; *) false ;; esac; }

tlc_version=1.7.4
tlc_sha256=936a262061c914694dfd669a543be24573c45d5aa0ff20a8b96b23d01e050e88
jar=${TLC_JAR:-${XDG_CACHE_HOME:-$HOME/.cache}/muxsy-verification/tla2tools-$tlc_version.jar}

sha256() {
    if command -v sha256sum >/dev/null 2>&1; then
        sha256sum "$1" | cut -d ' ' -f 1
    else
        shasum -a 256 "$1" | cut -d ' ' -f 1
    fi
}

tlc_ready=false
need_tlc() {
    $tlc_ready && return 0
    if [ ! -f "$jar" ]; then
        mkdir -p "$(dirname -- "$jar")"
        curl -fsSL -o "$jar.part" "https://github.com/tlaplus/tlaplus/releases/download/v$tlc_version/tla2tools.jar"
        mv "$jar.part" "$jar"
    fi
    if [ "$(sha256 "$jar")" != "$tlc_sha256" ]; then
        printf '%s is not TLA+ Tools v%s (sha256 mismatch)\n' "$jar" "$tlc_version" >&2
        exit 1
    fi
    command -v java >/dev/null 2>&1 || { echo "TLC needs java 11 or later on PATH" >&2; exit 1; }
    tlc_ready=true
}

scratch=$(mktemp -d)
failed=false
fail() { failed=true; printf '%s\n' "$*" >&2; }

# model AREA DIR/MODULE CONFIG EXPECTED [finding]: a pass is a full search
# with no violation; a broken variant, or a known finding in the code, must
# violate exactly the named invariant.
model() {
    need_tlc
    dir=$(dirname -- "$2"); name=$(basename -- "$2")
    out="$scratch/$1/$dir-$3"
    mkdir -p "$out"
    cp "$here/$2.tla" "$here/$dir/$3.cfg" "$out/"
    code=0
    (cd "$out" && java -XX:+UseParallelGC -cp "$jar" tlc2.TLC -workers 1 -config "$3.cfg" "$name" >tlc.out 2>&1) || code=$?
    if [ "$4" = pass ] && [ "$code" -eq 0 ]; then
        printf '%s model %s/%s: pass (%s)\n' "$1" "$dir" "$3" "$(grep -o '[0-9]* distinct states found' "$out/tlc.out")"
    elif [ "$4" != pass ] && [ "$code" -eq 12 ] && grep -Fq "Invariant $4 is violated." "$out/tlc.out"; then
        if [ "${5:-}" = finding ]; then
            printf '%s model %s/%s: known finding, %s still breaks\n' "$1" "$dir" "$3" "$4"
        else
            printf '%s model %s/%s: counterexample to %s, as expected\n' "$1" "$dir" "$3" "$4"
        fi
    else
        fail "$1 model $dir/$3: UNEXPECTED (want $4, TLC exit $code): $out/tlc.out"
    fi
}

# gotest AREA LABEL DIR PACKAGE ARGS...: one go test run, from DIR.
gotest() {
    area=$1 label=$2 dir=$3; shift 3
    out="$scratch/$area/$(echo "$label-$1" | tr '/. ' '___').out"
    mkdir -p "$(dirname -- "$out")"
    if (cd "$dir" && go test "$@" >"$out" 2>&1); then
        printf '%s %s %s: pass\n' "$area" "$label" "$1"
    else
        fail "$area $label $1: FAIL: $out"
        grep -E '^(\s*--- FAIL|\s+\S+_test\.go:)' "$out" >&2 || tail -n 20 "$out" >&2
    fi
}

grep -v '^#' "$here/cases" | while read -r area kind a b c d; do
    [ -n "$area" ] && wanted "$area" || continue
    case "$kind" in
        model) model "$area" "$a" "$b" "$c" "$d" ;;
        guards) gotest "$area" guards "$module" "$a" -run "$b" -count=1 ;;
        fuzz) gotest "$area" "fuzz $b" "$module" "$a" -run '^$' -fuzz "^$b\$" -fuzztime "${c:-5s}" ;;
        e2e) if $e2e; then gotest "$area" e2e "$module/e2e" "$a" -run "$b" -count=1 -timeout=600s; fi ;;
        *) fail "cases: unknown kind $kind" ;;
    esac
    if $failed; then echo failed >"$scratch/failed"; fi
done

if [ -f "$scratch/failed" ]; then
    printf 'outputs kept in %s\n' "$scratch" >&2
    exit 1
fi
rm -rf "$scratch"
