# NetBird Manager

NetBird Manager is a small CLI tool to manage NetBird containers and backups.

## Install on Ubuntu 24.04

Run this command to install the latest release binary into `~/.local/opt/netbird-manager/` and expose it as `nbm`:

```bash
curl -fsSL https://raw.githubusercontent.com/Hipstershiba/netbird-mgmt/main/scripts/install-netbird-manager.sh -o /tmp/install-netbird-manager.sh && bash /tmp/install-netbird-manager.sh https://github.com/Hipstershiba/netbird-mgmt/releases/latest/download/netbird-manager
```

If you prefer to install from a specific release tag, replace the URL with the desired version.

## Build locally

```bash
cd /home/suporte/.local/opt/netbird-mgmt
chmod +x scripts/build-linux-amd64.sh
./scripts/build-linux-amd64.sh
```

## Usage

```bash
nbm --help
```
