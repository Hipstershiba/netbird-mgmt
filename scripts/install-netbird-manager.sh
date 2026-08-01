#!/usr/bin/env bash
set -euo pipefail

if [ "$#" -lt 1 ]; then
  echo "Usage: $0 <download-url> [install-dir]" >&2
  echo "Example: $0 https://example.com/netbird-manager" >&2
  exit 1
fi

DOWNLOAD_URL="$1"
INSTALL_DIR="${2:-${INSTALL_DIR:-$HOME/.local/opt/netbird-manager}}"
BIN_DIR="${BIN_DIR:-$HOME/.local/bin}"

mkdir -p "$INSTALL_DIR" "$BIN_DIR"

curl -fsSL "$DOWNLOAD_URL" -o "$INSTALL_DIR/netbird-manager"
chmod +x "$INSTALL_DIR/netbird-manager"
ln -sf "$INSTALL_DIR/netbird-manager" "$BIN_DIR/nbm"

mkdir -p "$HOME"
if ! grep -Fq 'export PATH="$HOME/.local/bin:$PATH"' "$HOME/.bashrc" 2>/dev/null; then
  printf '\n# NetBird Manager\nexport PATH="$HOME/.local/bin:$PATH"\n' >> "$HOME/.bashrc"
fi

printf 'Installed binary: %s\n' "$INSTALL_DIR/netbird-manager"
printf 'Alias: %s\n' "$BIN_DIR/nbm"
printf 'Run: source ~/.bashrc && nbm --help\n'
