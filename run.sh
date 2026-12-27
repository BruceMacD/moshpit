#!/usr/bin/env bash
set -euo pipefail
cd -- "$(dirname -- "$0")"

if ! command -v air >/dev/null; then
  echo 'Air is required. Install it with: go install github.com/air-verse/air@latest' >&2
  exit 1
fi

tmp=$(mktemp -d .moshpit-air.XXXXXX)
# A detached server launches its own executable for each MCP connection,
# including after the watcher has cleaned up its temporary build directory.
bin=.moshpit-air.bin
mkdir -p "$bin"
watcher=
pit=
reload=0

stop() {
  if [[ -n $1 ]]; then
    kill -TERM "$1" 2>/dev/null || true
    wait "$1" 2>/dev/null || true
  fi
}

cleanup() {
  trap '' USR1
  stop "$watcher"
  stop "$pit"
  rm -rf -- "$tmp"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
trap 'exit 129' HUP
trap 'reload=1' USR1

# Air runs its children outside the terminal's foreground process group.
# Have it signal us after each successful build so Moshpit keeps the real TTY.
air -tmp_dir "$tmp" -log.silent true \
  -build.cmd "go build -o $tmp/moshpit ./cmd/moshpit" \
  -build.entrypoint /bin/kill -build.args_bin="-USR1,$$" \
  -build.include_ext go,mod,sum,json,sh -build.delay 200 -build.stop_on_error true &
watcher=$!

while :; do
  status=0
  wait "${pit:-$watcher}" || status=$?
  if (( !reload )); then
    exit "$status"
  fi
  reload=0
  stop "$pit"
  # A detached server can outlive the UI and still be running the old build.
  mv -f "$tmp/moshpit" "$bin/moshpit"
  "$bin/moshpit" --restart-server "$@" <&0 &
  pit=$!
done
