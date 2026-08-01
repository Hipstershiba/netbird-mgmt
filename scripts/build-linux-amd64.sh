#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "$0")/.." && pwd)"
OUT_DIR="$HOME/.local/opt/netbird-manager"
BIN_PATH="$OUT_DIR/netbird-manager"
mkdir -p "$OUT_DIR"

cd "$ROOT_DIR"
GOOS=linux GOARCH=amd64 go build -o "$BIN_PATH" ./netbird-mgmt.go

cat > "$OUT_DIR/README.txt" <<'EOF'
NetBird Manager binary
Install location: ~/.local/opt/netbird-manager/netbird-manager
Alias: nbm
EOF

mkdir -p "$HOME/.local/bin"
ln -sf "$BIN_PATH" "$HOME/.local/bin/nbm"

cat >> "$HOME/.bashrc" <<'EOF'

# NetBird Manager
export PATH="$HOME/.local/bin:$PATH"
EOF

chmod +x "$BIN_PATH" "$HOME/.local/bin/nbm"

printf 'Built: %s\n' "$BIN_PATH"
printf 'Alias: %s\n' "$HOME/.local/bin/nbm"
printf 'Run: source ~/.bashrc && nbm --help\n'
