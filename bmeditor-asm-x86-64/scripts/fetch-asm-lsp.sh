#!/bin/sh
set -eu

out=${1:?usage: fetch-asm-lsp.sh output-directory}
version=0.10.1
base="https://github.com/bergercookie/asm-lsp/releases/download/v$version"
tmp=$(mktemp -d)
trap 'rm -f "$tmp/asm-lsp-x86_64-unknown-linux-gnu.tar.gz" "$tmp/asm-lsp-x86_64-apple-darwin.tar.gz" "$tmp/asm-lsp-aarch64-apple-darwin.tar.gz"; rmdir "$tmp"' EXIT

fetch() {
  asset=$1
  target=$2
  digest=$3
  archive="$tmp/$asset"

  curl -fsSL --retry 3 "$base/$asset" -o "$archive"
  printf '%s  %s\n' "$digest" "$archive" | sha256sum --check --status
  tar -xOzf "$archive" asm-lsp > "$out/$target"
  chmod 755 "$out/$target"
}

mkdir -p "$out"
fetch asm-lsp-x86_64-unknown-linux-gnu.tar.gz asm-lsp-linux-amd64 2a2f386c10348e365df484d5c66d084813e7dbf8ab4e9eb7a7cc0bb0acf2f8f8
fetch asm-lsp-x86_64-apple-darwin.tar.gz asm-lsp-darwin-amd64 900c0c95bb2cf0a65102beb09031496e3ed2d31b85dbbe3ef8cae5ffbe493a07
fetch asm-lsp-aarch64-apple-darwin.tar.gz asm-lsp-darwin-arm64 affc8917d5bb6f44805c2e964ad07cf7e0799ecfaa7686f7a5cea9efa00bc575
