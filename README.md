# MeshCore Sentinel

Safe `#ping` channel auto-responder and RAM-buffered portable RF collector for MeshCore handhelds (EU_868).

- **Thin Python bridge** (`bridge/meshcore_bridge.py` using official `meshcore_py`): USB Serial (Proxmox LXC / PC), BLE (CachyOS PC), or TCP.
- **Pure-stdlib Go core**: correlation, trigger-less `#ping` anti-loop safety gate, adaptive 2-byte path replies (`<= 135B` ASCII, zero emojis), RAM-first SSD-safe storage, daily AI digests, and read-only `:8090` LAN export API.

## Safety Defaults
- `observe_only: true` out of the box (zero RF TX until explicitly flipped to `false`).
- Replies only on `#ping` to short explicit triggers (`ping`, `!ping`, `test`, etc.) with self-ignore + anti-bot loop guard — no `@Bot` required.
- EU_868 rate limits: `1.5-3.5s` jitter, `15s` dedup, `60s` per-sender cooldown, `15s` per-channel spacing, `6/10m` & `20/hr` global cap, `max_response_hops: 6`.

## Tests
```sh
go test -p 2 ./...
python3 -m unittest discover -s bridge -v
```

## Proxmox LXC Deployment (GitHub Workflow)
1. Initial bootstrap over SSH: `sudo sh deploy/install-lxc.sh https://github.com/viktorcsati/meshcore-sentinel.git`
2. Subsequent updates from GitHub: `sudo sh /opt/meshcore-sentinel/deploy/update.sh`

## Portable AI Data Endpoints (`:8090`)
- `GET /api/health`
- `GET /api/summaries` / `GET /api/summaries/latest.json`
- `GET /api/events/YYYY-MM-DD.jsonl`
- `GET /api/bundle/latest.tar.gz`

See [`INTENT.md`](INTENT.md) for invariants and [`AGENTS.md`](AGENTS.md) for coding rules.
