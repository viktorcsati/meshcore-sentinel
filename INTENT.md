# MeshCore Sentinel — Intent & Invariants (INTENT.md)

## Problem Statement
Operators on MeshCore EU_868 need a lightweight, safe way to confirm whether their handheld transmissions get out through local repeaters and to collect portable RF telemetry for offline analysis by Daedalus or other AI tools — without risking LoRa channel floods, SSD wear on a Proxmox LXC, or hand-porting MeshCore's binary wire protocol.

## Architecture
- **Thin Python radio bridge** (`bridge/meshcore_bridge.py`, official `meshcore_py`): handles USB Serial (Proxmox LXC / PC), BLE (CachyOS PC), and TCP connections, streaming normalized NDJSON over stdin/stdout pipes.
- **Pure-stdlib Go core daemon**: handles correlation, trigger-less `#ping` safety gating, adaptive 2-byte path replies, RAM-first SSD-safe storage, daily AI summaries, and a read-only LAN export HTTP API.
- **Offline mock transport** (`internal/transport/mock.go`): allows deterministic testing without physical radio hardware.

## Non-Negotiable Invariants

- **INV-1 (Zero External Go Deps):** `go.mod` must have zero `require` directives so builds succeed offline inside Daedalus (`GOPROXY=off`, `GOSUMDB=off`).
- **INV-2 (Observe-Only Default):** Default `observe_only` is `true` (and `-dry-run` forces `true`). No RF transmit occurs until explicitly disabled in config; suppressed/dry-run decisions are still recorded.
- **INV-3 (Safe Trigger-less `#ping` Without `@Bot`):**
  - Only responds on channels in `allowed_channels` (default `["#ping"]`).
  - Matches short explicit triggers (`ping`, `ping?`, `!ping`, `test`, `test?`, `echo`, `check`, `radio check`) as exact/trimmed lowercase matches (with optional trailing punctuation) and `len(trimmed) <= 32`. Never substring-match inside prose.
  - Hard-ignores messages from self (`sender` matches `bot_name` or `sender_pubkey` matches `bot_pubkey`).
  - Hard-ignores any message containing reply/bot markers (`pong`, `ack`, `snr`, `rssi`, `dbm`, `hops`, `direct`, `|`, `->`, `>`, `@`) to prevent two ping bots from entering a loop.
- **INV-4 (Pure-ASCII Adaptive 2B Reply Format, `<= 135` bytes):**
  - Zero emojis, zero non-ASCII bytes.
  - Format: `Pong @<sender> | <hops>h <path> | SNR <snr>dB RSSI <rssi>`
  - Adaptive 2-byte path (4 lowercase hex chars per hop):
    - `0` hops: `direct`
    - `1..5` hops: all hashes joined by `>` (e.g. `a1b2>c3d4>e5f6`)
    - `6+` hops: `first>..>last3` (e.g. `a1b2>..>d4e5>f607>8899`)
  - `<sender>` sanitized to ASCII and truncated to max 14 chars.
  - Final reply hard-clamped to `<= 135` bytes (under MeshCore 160-byte `MAX_TEXT_LEN` including `<BotName>: `).
- **INV-5 (EU_868 Airtime Rate Limits):**
  - Jitter delay: `1500ms..3500ms` (configurable).
  - Duplicate suppression: `15s` on `(channel, sender, text)`.
  - Per-sender cooldown: `60s`.
  - Per-channel spacing: `15s`.
  - Global rolling TX caps: `6` per 10 minutes AND `20` per hour.
  - Max response hops: `6` (drops distant regional floods).
- **INV-6 (RAM-First SSD Protection):**
  - Accumulate NDJSON events in memory; flush to disk every `flush_interval_sec` (default `900` = 15m), when buffered bytes `>= flush_max_bytes` (default `262144` = 256KB), or on graceful `SIGTERM`/`SIGINT`.
  - Rotate past-day `YYYY-MM-DD.jsonl` to `YYYY-MM-DD.jsonl.gz`.
  - Prune raw event files older than `retention_days` (default `30`) or oldest-first whenever raw storage exceeds `max_storage_mb` (default `64`).
  - Keep compact daily AI digests (`summaries/YYYY-MM-DD.summary.json`) for `summary_retention_days` (default `365`).
- **INV-7 (Toggleable Capture Scope):** `capture_mode` supports `"all"` (default) or `"ping_only"`, with per-type toggles (`log_rx_raw`, `log_adverts`, `log_other_channels`).
- **INV-8 (Pluggable Responder Registry):** All auto-replies implement `responder.Handler` and dispatch through `responder.Registry` so future commands plug in cleanly without modifying transport or safety code.
- **INV-9 (Read-Only LAN HTTP Export API):** Listens on `http_listen` (default `0.0.0.0:8090`, optional bearer token) serving:
  - `GET /api/health`
  - `GET /api/summaries`
  - `GET /api/summaries/latest.json`
  - `GET /api/events/{date}.jsonl` (strict `YYYY-MM-DD` validation; transparently serves `.jsonl.gz` when rotated)
  - `GET /api/bundle/latest.tar.gz` (portable tarball of summaries + recent raw logs for Daedalus/AI analysis)
- **INV-10 (Smart Modularity & Offline Verification):** Keep functions concise (`≤80–120` lines) and modules cohesive (`300–350` lines soft cap for `.go` logic, `450–500` for declarative/atlas/CSS/HTML files; `≥40`-line domain-named floor; Boy-Scout cadence) with deterministic offline unit/integration tests using injectable clocks and `MockTransport`.
