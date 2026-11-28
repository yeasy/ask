#!/bin/sh
# Install ASK (Agent Skills Kit) on macOS or Linux.
#
#   curl -fsSL https://raw.githubusercontent.com/yeasy/ask/main/install.sh | sh
#
# Options (environment variables):
#   ASK_VERSION      version to install, e.g. 1.12.2 (default: latest release)
#   ASK_INSTALL_DIR  target directory (default: /usr/local/bin if writable,
#                    otherwise ~/.local/bin)
#
# The archive is verified against the release's checksums.txt before anything
# is installed. Files downloaded with curl are not quarantined, so macOS runs
# the binary without a Gatekeeper prompt. No sudo is used.
set -eu

REPO="yeasy/ask"

say() { printf '%s\n' "$*"; }
fail() { printf 'Error: %s\n' "$*" >&2; exit 1; }

need() { command -v "$1" > /dev/null 2>&1 || fail "$1 is required"; }
need curl
need tar
need uname

case "$(uname -s)" in
  Darwin) os=darwin ;;
  Linux) os=linux ;;
  *) fail "unsupported OS $(uname -s); on Windows use install.ps1 (see https://github.com/$REPO#installation)" ;;
esac

case "$(uname -m)" in
  x86_64 | amd64) arch=amd64 ;;
  arm64 | aarch64) arch=arm64 ;;
  *) fail "unsupported architecture $(uname -m)" ;;
esac

if command -v sha256sum > /dev/null 2>&1; then
  sha256() { sha256sum "$1" | cut -d' ' -f1; }
elif command -v shasum > /dev/null 2>&1; then
  sha256() { shasum -a 256 "$1" | cut -d' ' -f1; }
else
  fail "sha256sum or shasum is required to verify the download"
fi

version="${ASK_VERSION:-}"
if [ -z "$version" ]; then
  # Follow the /releases/latest redirect instead of calling the API, which is
  # rate limited for anonymous clients.
  latest_url="$(curl -fsSLI -o /dev/null -w '%{url_effective}' "https://github.com/$REPO/releases/latest")" ||
    fail "could not look up the latest release"
  version="${latest_url##*/}"
fi
version="${version#v}"
case "$version" in
  '' | *[!0-9A-Za-z.+-]*) fail "invalid version '$version'" ;;
esac

archive="ask_${version}_${os}_${arch}.tar.gz"
base="https://github.com/$REPO/releases/download/v$version"

tmp="$(mktemp -d 2> /dev/null || mktemp -d -t ask-install)"
trap 'rm -rf "$tmp"' EXIT INT TERM

say "Downloading ASK $version ($os/$arch)..."
curl -fsSL --retry 3 -o "$tmp/$archive" "$base/$archive" ||
  fail "download failed: $base/$archive"
curl -fsSL --retry 3 -o "$tmp/checksums.txt" "$base/checksums.txt" ||
  fail "download failed: $base/checksums.txt"

expected="$(awk -v f="$archive" '$2 == f { print $1 }' "$tmp/checksums.txt")"
[ -n "$expected" ] || fail "$archive is not listed in checksums.txt"
actual="$(sha256 "$tmp/$archive")"
[ "$expected" = "$actual" ] || fail "checksum mismatch for $archive (expected $expected, got $actual)"

tar -xzf "$tmp/$archive" -C "$tmp" ask
chmod 0755 "$tmp/ask"

dir="${ASK_INSTALL_DIR:-}"
if [ -z "$dir" ]; then
  if [ -d /usr/local/bin ] && [ -w /usr/local/bin ]; then
    dir=/usr/local/bin
  else
    dir="$HOME/.local/bin"
  fi
fi
mkdir -p "$dir" || fail "cannot create $dir"
[ -w "$dir" ] || fail "$dir is not writable; set ASK_INSTALL_DIR to a directory you own"
mv -f "$tmp/ask" "$dir/ask"

say "Installed ask $version to $dir/ask"
case ":$PATH:" in
  *":$dir:"*) ;;
  *)
    say ""
    say "$dir is not on your PATH. Add it, for example:"
    say "  echo 'export PATH=\"$dir:\$PATH\"' >> ~/.profile"
    ;;
esac
say ""
say "Get started:  ask init"
