#!/bin/sh
# Served at https://moshpit.sh/install and embedded in pit update.
set -eu

fail() {
  printf 'Moshpit: %s\n' "$*" >&2
  exit 1
}

fetch() {
  curl -qfsSL --proto '=https' --proto-redir '=https' --connect-timeout 10 --retry 2 "$1"
}

digest() {
  if command -v sha256sum >/dev/null 2>&1; then
    sum=$(sha256sum < "$1") || fail "Could not checksum $1"
  elif command -v shasum >/dev/null 2>&1; then
    sum=$(shasum -a 256 < "$1") || fail "Could not checksum $1"
  else
    fail "Install sha256sum or shasum to verify the download."
  fi
  printf '%s\n' "${sum%% *}"
}

main() {
  bin=${HOME:?}/.local/bin
  # Only pit update passes an executable. A source build or another copy on
  # PATH must never install or update a different copy in this directory.
  if [ "$#" -gt 0 ] && { [ ! -L "$bin/pit" ] || [ ! "$1" -ef "$bin/moshpit" ]; }; then
    fail "Update this copy with its original install method. For a source build, run git pull --ff-only && go install ./cmd/... in your Moshpit checkout with the same GOBIN."
  fi
  if [ -L "$bin/pit" ]; then
    [ "$(readlink "$bin/pit")" = moshpit ] || fail "Refusing to replace $bin/pit."
  elif [ -e "$bin/pit" ] || [ -e "$bin/moshpit" ]; then
    fail "Existing installation in $bin. Update it with its original install method."
  fi
  if [ -L "$bin/moshpit" ] || { [ -e "$bin/moshpit" ] && [ ! -f "$bin/moshpit" ]; }; then
    fail "Refusing to replace $bin/moshpit."
  fi

  case $(uname -s) in
    Darwin) os=darwin ;;
    Linux) os=linux ;;
    *) fail "This installer supports macOS and Linux." ;;
  esac
  case $(uname -m) in
    arm64|aarch64) arch=arm64 ;;
    x86_64|amd64) arch=amd64 ;;
    *) fail "This installer supports ARM64 and x86-64." ;;
  esac

  # Resolve latest only once so a concurrent release can't change the binary.
  releases=https://github.com/BruceMacD/moshpit/releases
  manifest=$(fetch "$releases/latest/download/checksums.txt") ||
    fail "Could not fetch the latest public release. See https://moshpit.sh/docs/#install"
  record=$(printf '%s\n' "$manifest" | awk -v target="$os-$arch" '
    NF == 2 && length($1) == 64 && $1 ~ /^[0-9a-f]+$/ &&
    $2 ~ ("^moshpit-v[0-9]+[.][0-9]+[.][0-9]+-" target "$") {print $1, $2; count++}
    END {if (count != 1) exit 1}
  ') || fail "Expected one checksum for $os-$arch."
  expected=${record%% *}
  asset=${record#* }
  tag=${asset#moshpit-}
  tag=${tag%-"$os"-"$arch"}

  mkdir -p "$bin"
  if [ -x "$bin/moshpit" ] && [ "$(digest "$bin/moshpit")" = "$expected" ]; then
    printf 'Moshpit %s is already installed.\n' "$tag"
  else
    tmp=$(mktemp -d "$bin/.moshpit.XXXXXXXX")
    trap 'rm -rf "$tmp"' EXIT
    trap 'exit 1' HUP INT TERM
    fetch "$releases/download/$tag/$asset" > "$tmp/moshpit" || fail "Download failed."
    [ "$(digest "$tmp/moshpit")" = "$expected" ] || fail "Checksum mismatch. Installation stopped."
    chmod 755 "$tmp/moshpit"
    [ -L "$bin/pit" ] || ln -s moshpit "$bin/pit"
    mv -f "$tmp/moshpit" "$bin/moshpit"
    printf 'Installed Moshpit %s in %s\n' "$tag" "$bin"
    # The first release predates the install hook.
    if [ "$tag" != v0.0.1 ]; then
      "$bin/moshpit" --restart-if-running </dev/null ||
        fail "Could not restart the server. When work finishes, run pit close and reopen pit."
    fi
  fi
  if [ "$#" -eq 0 ]; then
    if [ "$(command -v pit || true)" = "$bin/pit" ]; then
      printf '\nRun `pit` to get started.\n'
    else
      printf '\nRun `~/.local/bin/pit` to get started.\n'
    fi
  fi
}

main "$@"
