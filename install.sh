#!/bin/sh
# Installs (or updates) the Turbo Button command line on a Linux server.
#
#   curl -fsSL https://raw.githubusercontent.com/flesheatingbug/Turbo-Button/main/install.sh | sudo sh
#
# It downloads the latest build, checks it against the published SHA-256 checksum and puts it in
# /usr/local/bin/turbobutton. Nothing else is changed and nothing is started.
set -eu

DEST="${TURBO_DEST:-/usr/local/bin/turbobutton}"
BASE="${TURBO_BASE:-https://github.com/flesheatingbug/Turbo-Button/releases/download/latest}"

fail() { echo "Turbo Button wasn't installed: $*" >&2; exit 1; }

fetch() { # url file
  if command -v curl >/dev/null 2>&1; then curl -fsSL --retry 3 -o "$2" "$1"
  elif command -v wget >/dev/null 2>&1; then wget -q -O "$2" "$1"
  else fail "it needs curl or wget (apt install curl)"; fi
}

main() {
  [ "$(uname -s)" = Linux ] || fail "this is for Linux"
  case "$(uname -m)" in
    x86_64|amd64) asset=TurboButton-linux-x86_64 ;;
    aarch64|arm64) asset=TurboButton-linux-arm64 ;;
    *) fail "there's no build for $(uname -m), only 64-bit Intel/AMD and ARM" ;;
  esac
  dir=$(dirname "$DEST")
  mkdir -p "$dir" 2>/dev/null && [ -w "$dir" ] || fail "can't write to $dir. Run it as root (with sudo, or after su -)"

  # Next to the final place, so the finished file can be moved in at once.
  tmp=$(mktemp -d "$dir/.turbobutton-install.XXXXXX")
  trap 'rm -rf "$tmp"' EXIT
  trap 'exit 1' HUP INT TERM

  echo "Downloading $asset..."
  fetch "$BASE/SHA256SUMS" "$tmp/SHA256SUMS" || fail "couldn't download the checksums. If a new build is being published, try again in a minute"
  fetch "$BASE/$asset" "$tmp/turbobutton" || fail "couldn't download $asset"
  want=$(awk -v a="$asset" '$2 == a || $2 == "*" a { print $1 }' "$tmp/SHA256SUMS")
  got=$(sha256sum "$tmp/turbobutton" | cut -d' ' -f1)
  [ -n "$want" ] && [ "$want" = "$got" ] || fail "the download doesn't match its published checksum. Try again in a minute"

  chmod 755 "$tmp/turbobutton"
  # Builds before 0.18.0 have no commands and would start a session here, hence the time limit.
  timeout 10 "$tmp/turbobutton" version </dev/null >/dev/null 2>&1 || fail "the downloaded program doesn't run its commands on this machine"
  mv -f "$tmp/turbobutton" "$DEST"
  echo "Installed $("$DEST" version) in $DEST"
  echo
  echo "Check this machine:   sudo turbobutton scan"
  echo "All commands:         turbobutton help"
}

main "$@"
