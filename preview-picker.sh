#!/usr/bin/env bash
# Build muxsy from the checkout you are standing in and preview it, by
# default in a throwaway tmux server that cannot touch your real sessions, or
# with --real as a popup on the tmux server you are already running.
#
# Run it from any worktree: the module is found from the current directory,
# either by walking up to it or at <git toplevel>/pub/muxsy.
set -euo pipefail

usage() {
  cat <<'EOF'
usage: preview-picker.sh [--real] [--config FILE | --no-config] [--no-attach]

Builds muxsy from the current worktree, then previews it.

Default: a private tmux server with a few demo sessions, and a daemon of this
build with its own state, in a temp directory that is deleted when you detach
(prefix d). Nothing touches your real sessions or your daemon.

  --real         open the picker as a popup on your running tmux server instead.
                 It talks to your running daemon, or starts this build's, lists
                 your real sessions, and Ctrl-X and your config's hooks act on
                 them for real. Without --config or --no-config the daemon loads
                 your own ~/.config/muxsy/init.lua, if you have one.
  --config FILE  init.lua to load (sandbox default: none)
  --no-config    load no init.lua, the neutral defaults
  --no-attach    sandbox only: start it and print how to attach and clean up
EOF
}

config_mode=default
config_file=
attach=1
real=0
while [ $# -gt 0 ]; do
  case "$1" in
    --config)
      [ $# -ge 2 ] || { usage >&2; exit 2; }
      config_mode='file'
      config_file=$2
      shift
      ;;
    --no-config) config_mode=none ;;
    --real) real=1 ;;
    --no-attach) attach=0 ;;
    -h | --help) usage; exit 0 ;;
    *) usage >&2; exit 2 ;;
  esac
  shift
done

is_module() {
  [ -f "$1/go.mod" ] && grep -q '^module github.com/napisani/muxsy$' "$1/go.mod"
}

find_module() {
  local dir=$PWD top
  while [ "$dir" != "/" ]; do
    if is_module "$dir"; then
      echo "$dir"
      return 0
    fi
    dir=$(dirname "$dir")
  done
  if top=$(git rev-parse --show-toplevel 2>/dev/null) && is_module "$top/pub/muxsy"; then
    echo "$top/pub/muxsy"
    return 0
  fi
  return 1
}

module=$(find_module) || {
  echo "preview-picker: no muxsy module found from $PWD" >&2
  echo "run it inside a monorepo worktree or pub/muxsy" >&2
  exit 1
}

for tool in go tmux; do
  command -v "$tool" >/dev/null || { echo "preview-picker: $tool is not installed" >&2; exit 1; }
done

if [ "$real" = 1 ]; then
  # The popup outlives this script, so its binary and log stay put, in a
  # directory only this user can write: a shared temp directory would let
  # another user replace the binary that the popup runs.
  work=${XDG_CACHE_HOME:-$HOME/.cache}/muxsy-preview
  mkdir -p "$(dirname "$work")"
  # Created owner-only in one step; an existing directory is checked below.
  mkdir -m 700 "$work" 2>/dev/null || true
  if [ ! -d "$work" ] || [ ! -O "$work" ]; then
    echo "preview-picker: $work is not owned by you; refusing to run a binary from it" >&2
    exit 1
  fi
  chmod 700 "$work"
else
  work=$(mktemp -d "${TMPDIR:-/tmp}/muxsy-preview.XXXXXX")
fi
# The sandbox server is the default one under its own TMUX_TMPDIR, which is
# the server the sandbox's daemon reaches: the daemon runs plain tmux.
# -f /dev/null keeps the user's tmux.conf out of it.
tmux_dir=$work/tmux
socket=$tmux_dir/tmux-$(id -u)/default
tmux_cmd=(env -u TMUX -u TMUX_PANE "TMUX_TMPDIR=$tmux_dir" tmux -S "$socket" -f /dev/null)
sandbox_env=("MUXSY_RUNTIME_DIR=$work/run" "MUXSY_STATE_DIR=$work/state" "TMUX_TMPDIR=$tmux_dir")

cleanup() {
  env -u TMUX -u TMUX_PANE "${sandbox_env[@]}" "$work/muxsy" daemon stop >/dev/null 2>&1 || true
  env -u TMUX -u TMUX_PANE tmux -S "$socket" kill-server 2>/dev/null || true
  rm -rf "$work"
}
if [ "$attach" = 1 ] && [ "$real" = 0 ]; then
  trap cleanup EXIT
fi

echo "building $module"
(cd "$module" && go build -o "$work/muxsy" ./cmd/muxsy)

# An empty config path means "leave MUXSY_CONFIG unset": the picker then
# reads the user's own init.lua.
case "$config_mode" in
  default)
    if [ "$real" = 1 ]; then config=; else config=$work/no-init.lua; fi
    ;;
  file) config=$(cd "$(dirname "$config_file")" && pwd)/$(basename "$config_file") ;;
  none) config=$work/no-init.lua ;;
esac
if [ "$config_mode" = file ] && [ ! -f "$config" ]; then
  echo "preview-picker: config $config not found" >&2
  exit 1
fi
# The picker command line, quoted for the shell tmux runs it in. In the
# sandbox it, and the daemon it starts, keep to the sandbox.
printf -v picker_cmd '%q ' env "MUXSY_LOG=$work/picker.log"
if [ "$real" = 0 ]; then
  printf -v picker_cmd '%s%q %q %q ' "$picker_cmd" "${sandbox_env[@]}"
fi
if [ -n "$config" ]; then
  printf -v picker_cmd '%s%q ' "$picker_cmd" "MUXSY_CONFIG=$config"
fi
printf -v picker_cmd '%s%q pick' "$picker_cmd" "$work/muxsy"

if [ "$real" = 1 ]; then
  if ! tmux list-sessions >/dev/null 2>&1; then
    echo "preview-picker: no running tmux server to preview on" >&2
    exit 1
  fi
  # Outside tmux there is no current client, so use the most recent one.
  client_args=()
  if [ -z "${TMUX:-}" ]; then
    client=$(tmux list-clients -F '#{client_name}' | head -n 1)
    [ -n "$client" ] || { echo "preview-picker: no tmux client is attached" >&2; exit 1; }
    client_args=(-c "$client")
  fi
  echo "REAL tmux server: Ctrl-X and your config's hooks act on real sessions"
  echo "log: $work/picker.log"
  exec tmux display-popup ${client_args[@]+"${client_args[@]}"} -E -w 90% -h 90% "$picker_cmd"
fi

# Sessions start in a throwaway directory, never in the checkout, so removing
# one in the picker cannot reach any worktree.
home=$work/home
mkdir -p "$home"
mkdir -m 700 -p "$(dirname "$socket")"
for name in api web notes _popup_api_scratch _proctmux-dev; do
  "${tmux_cmd[@]}" new-session -d -s "$name" -c "$home"
done

"${tmux_cmd[@]}" new-session -d -s picker -x 120 -y 30 -c "$home" \
  "$picker_cmd; echo; read -rp 'picker exited; press enter to close '"

# Inside an outer tmux, attaching to another server needs $TMUX unset.
unset TMUX

if [ "$attach" = 0 ]; then
  echo "sandbox: $work"
  echo "attach:  env -u TMUX tmux -S $socket attach -t picker"
  echo "clean:   env ${sandbox_env[*]} $work/muxsy daemon stop; tmux -S $socket kill-server; rm -rf $work"
  exit 0
fi

echo "picker is running in a throwaway tmux; detach (prefix d) to stop it"
"${tmux_cmd[@]}" attach -t picker || true
echo "picker log was $work/picker.log (deleted with the sandbox)"
