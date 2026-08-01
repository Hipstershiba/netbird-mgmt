#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "$0")/.." && pwd)"
OUT_DIR="$ROOT_DIR/dist"
BIN_NAME="netbird-manager"
VERSION="${1:-latest}"

mkdir -p "$OUT_DIR"
cd "$ROOT_DIR"

GOOS=linux GOARCH=amd64 go build -o "$OUT_DIR/$BIN_NAME" ./netbird-mgmt.go

cd "$OUT_DIR"
chmod +x "$BIN_NAME"

cat > "install.sh" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail
INSTALL_DIR="${HOME}/.local/opt/netbird-manager"
BIN_DIR="${HOME}/.local/bin"
mkdir -p "$INSTALL_DIR" "$BIN_DIR"
curl -fsSL "${1:-https://github.com/Hipstershiba/netbird-mgmt/releases/latest/download/netbird-manager}" -o "$INSTALL_DIR/netbird-manager"
chmod +x "$INSTALL_DIR/netbird-manager"
ln -sf "$INSTALL_DIR/netbird-manager" "$BIN_DIR/nbm"
if ! grep -Fq 'export PATH="$HOME/.local/bin:$PATH"' "$HOME/.bashrc" 2>/dev/null; then
  printf '\n# NetBird Manager\nexport PATH="$HOME/.local/bin:$PATH"\n' >> "$HOME/.bashrc"
fi
printf 'Installed to %s\n' "$INSTALL_DIR/netbird-manager"
EOF

chmod +x install.sh

printf 'Built: %s\n' "$OUT_DIR/$BIN_NAME"
printf 'Release artifact ready in: %s\n' "$OUT_DIR"
printf 'Use GitHub Releases to upload the files from this directory.\n'
