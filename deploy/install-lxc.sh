#!/bin/sh
# Initial Proxmox LXC bootstrap (Debian/Ubuntu) for meshcore-sentinel.
set -eu

APP_DIR=/opt/meshcore-sentinel
REPO_URL="${1:-https://github.com/viktorcsati/meshcore-sentinel.git}"

id meshcore >/dev/null 2>&1 || useradd --system --home-dir "$APP_DIR" --groups dialout --shell /usr/sbin/nologin meshcore
if [ ! -d "$APP_DIR/.git" ]; then
  git clone "$REPO_URL" "$APP_DIR"
fi

cd "$APP_DIR"
python3 -m venv "$APP_DIR/.venv"
"$APP_DIR/.venv/bin/pip" install --upgrade pip
"$APP_DIR/.venv/bin/pip" install -r "$APP_DIR/bridge/requirements.txt"

mkdir -p "$APP_DIR/bin" "$APP_DIR/data"
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o "$APP_DIR/bin/meshcore-sentinel.new" ./cmd/meshcore-sentinel
mv "$APP_DIR/bin/meshcore-sentinel.new" "$APP_DIR/bin/meshcore-sentinel"

if [ ! -f "$APP_DIR/config.json" ]; then
  cp "$APP_DIR/config.example.json" "$APP_DIR/config.json"
  echo "Created $APP_DIR/config.json (observe_only=true by default)."
fi

chown -R meshcore:dialout "$APP_DIR"
cp "$APP_DIR/deploy/meshcore-sentinel.service" /etc/systemd/system/meshcore-sentinel.service
systemctl daemon-reload
systemctl enable --now meshcore-sentinel
echo "Installed meshcore-sentinel. Check: systemctl status meshcore-sentinel"
