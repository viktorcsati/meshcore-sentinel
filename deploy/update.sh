#!/bin/sh
# GitHub fast-forward update script for Proxmox LXC.
set -eu

APP_DIR=/opt/meshcore-sentinel
cd "$APP_DIR"
git pull --ff-only
"$APP_DIR/.venv/bin/pip" install -q -r "$APP_DIR/bridge/requirements.txt"
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o "$APP_DIR/bin/meshcore-sentinel.new" ./cmd/meshcore-sentinel
mv "$APP_DIR/bin/meshcore-sentinel.new" "$APP_DIR/bin/meshcore-sentinel"
systemctl restart meshcore-sentinel
systemctl status --no-pager meshcore-sentinel
