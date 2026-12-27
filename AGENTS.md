# AGENTS.md — MeshCore Sentinel

Read `INTENT.md` before making changes.

## Hard Rules
1. **Zero external Go dependencies:** `go.mod` must remain pure Go standard library (`GOPROXY=off`, `GOSUMDB=off`).
2. **Modularity:** Keep every `.go` file `<180` lines (hard ceiling `250`). Add sibling files rather than growing monoliths.
3. **Safety invariants:** Never change `ObserveOnly` default away from `true`, never remove anti-loop/self-ignore checks, never emit non-ASCII/emojis in radio replies, and never exceed `135` bytes for TX replies.
4. **Offline tests:** Every new package must include deterministic `*_test.go` tests with injectable clocks or `transport.MockTransport` (no live serial/BLE/network).
5. **Verification command:** `go test -p 2 ./...`

## Package Map
- `internal/config` — JSON config loading, defaults, validation.
- `internal/protocol` — NDJSON bridge events, outbound commands, recorded event schema, ASCII sanitizer.
- `internal/transport` — `Transport` interface, `MockTransport`, `SubprocessTransport`.
- `internal/responder` — `Handler` interface, `Registry`, and (Goal 1) `PingHandler`.
- `internal/correlator` (Goal 1) — pairs `channel_msg` with `rx_log_data` for 2B hop hashes, SNR, RSSI.
- `internal/safety` (Goal 1) — trigger-less `#ping` gate, anti-loop guard, cooldowns, rolling TX caps.
- `internal/storage` (Goal 2) — RAM-first NDJSON collector, gzip rotation, hard MB cap, daily AI digest.
- `internal/api` (Goal 3) — read-only LAN HTTP export server.
- `internal/app` (Goal 4) — end-to-end runtime runner wired into `cmd/meshcore-sentinel/main.go`.
- `bridge/` — thin official `meshcore_py` stdio bridge (USB serial / BLE / TCP).
- `deploy/` — Proxmox LXC systemd unit, initial installer, and GitHub `ff-only` updater.
