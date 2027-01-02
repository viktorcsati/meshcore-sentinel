#!/usr/bin/env python3
"""Thin MeshCore companion stdio bridge powered by official meshcore_py.

Streams normalized single-line NDJSON events to stdout and accepts JSON commands
on stdin. All diagnostic logs go strictly to stderr.
"""

import argparse
import asyncio
import inspect
import json
import sys
import time
from datetime import datetime, timezone
from typing import Any, Dict, List, Optional

from repeater_poller import extract_lpp_telemetry, poll_repeater_async


def _utc_now() -> str:
    return datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")


def _log(msg: str) -> None:
    print(f"[meshcore_bridge] {msg}", file=sys.stderr, flush=True)


def _emit(event: Dict[str, Any]) -> None:
    print(json.dumps(event, ensure_ascii=True, separators=(",", ":")), flush=True)


def split_channel_text(raw_text: str) -> tuple[str, str]:
    """Split 'SenderName: message body' into (sender, body)."""
    if ":" in raw_text:
        sender, body = raw_text.split(":", 1)
        return sender.strip(), body.strip()
    return "", raw_text.strip()


def extract_path_hashes(raw_path: Any, hash_bytes: int = 2) -> List[str]:
    """Convert raw path bytes/hex list into lowercase hex hop tokens."""
    if not raw_path:
        return []
    if isinstance(raw_path, (bytes, bytearray)):
        step = max(1, hash_bytes)
        return [raw_path[i:i + step].hex() for i in range(0, len(raw_path), step)]
    if isinstance(raw_path, str):
        cleaned = raw_path.strip().lower().replace(":", "").replace(" ", "").replace(",", "")
        step = max(2, hash_bytes * 2)
        return [cleaned[i:i + step] for i in range(0, len(cleaned), step) if len(cleaned[i:i + step]) == step]
    if isinstance(raw_path, list):
        return [str(x).strip().lower() for x in raw_path if str(x).strip()]
    return []


def extract_path_from_packet_hex(packet_hex: str) -> tuple[int, List[str]]:
    """Decode hop_count and 1/2/3-byte path hashes directly from raw MeshCore packet hex."""
    cleaned = (packet_hex or "").strip()
    if len(cleaned) < 4:
        return 0, []
    try:
        raw = bytes.fromhex(cleaned)
    except ValueError:
        return 0, []
    if len(raw) < 2:
        return 0, []
    route = raw[0] & 0x03
    off = 1
    if route in (0, 3):
        off += 4
    if off >= len(raw):
        return 0, []
    plen_byte = raw[off]
    off += 1
    hash_size = ((plen_byte >> 6) & 0x03) + 1
    hop_count = plen_byte & 0x3F
    if hop_count == 0 or off >= len(raw):
        return hop_count, []
    avail = min(hop_count * hash_size, len(raw) - off)
    usable = (avail // hash_size) * hash_size
    hashes = [raw[off + i:off + i + hash_size].hex() for i in range(0, usable, hash_size)]
    return hop_count, hashes


def _normalize_node_payload(info: Any, pk_hint: str = "") -> Optional[Dict[str, Any]]:
    """Extract normalized contact/advert fields from a meshcore_py payload."""
    if not isinstance(info, dict):
        return None
    pub = str(info.get("public_key") or info.get("pubkey") or pk_hint or "").strip().lower()
    if not pub:
        return None
    return {
        "public_key": pub,
        "name": str(info.get("adv_name") or info.get("name") or "").strip(),
        "lat": float(info.get("adv_lat", info.get("lat", 0.0)) or 0.0),
        "lon": float(info.get("adv_lon", info.get("lon", 0.0)) or 0.0),
        "node_type": int(info.get("type", info.get("node_type", 0)) or 0),
    }


async def _sync_radio_time_async(mc: Any) -> None:
    """Sync companion radio RTC clock to host UTC Unix time so repeater replay checks pass."""
    set_time = getattr(getattr(mc, "commands", None), "set_time", None)
    if not callable(set_time):
        return
    now_ts = int(time.time())
    try:
        res = set_time(now_ts)
        if inspect.isawaitable(res):
            await asyncio.wait_for(res, timeout=5.0)
        _log(f"synced radio clock to {now_ts}")
    except Exception as exc:
        _log(f"Failed to sync radio clock: {exc}")


async def _fetch_contacts_async(mc: Any) -> List[Dict[str, Any]]:
    """Fetch stored radio contacts cleanly without raising on offline/timeout."""
    get_contacts = getattr(getattr(mc, "commands", None), "get_contacts", None)
    if not callable(get_contacts):
        return []
    try:
        res = get_contacts()
        if inspect.isawaitable(res):
            res = await asyncio.wait_for(res, timeout=10.0)
        payload = getattr(res, "payload", res)
        if not isinstance(payload, dict):
            return []
        nodes: List[Dict[str, Any]] = []
        for pk, info in payload.items():
            norm = _normalize_node_payload(info, pk_hint=str(pk))
            if norm:
                nodes.append(norm)
        return nodes
    except Exception as exc:
        _log(f"Failed to fetch contacts: {exc}")
        return []


def normalize_channel_msg(payload: Dict[str, Any], channel_map: Optional[Dict[int, str]] = None) -> Dict[str, Any]:
    """Normalize a meshcore_py CHANNEL_MSG_RECV payload into our NDJSON schema."""
    ch_idx = int(payload.get("channel_idx", 0))
    ch_name = payload.get("channel_name") or (channel_map or {}).get(ch_idx, f"ch{ch_idx}")
    raw_text = str(payload.get("text", ""))
    sender = str(payload.get("sender", ""))
    text = raw_text
    if not sender:
        sender, text = split_channel_text(raw_text)
    return {
        "type": "channel_msg",
        "ts": str(payload.get("ts") or _utc_now()),
        "sender_timestamp": int(payload.get("sender_timestamp", 0) or 0),
        "channel_idx": ch_idx,
        "channel_name": ch_name,
        "sender": sender,
        "sender_pubkey": str(payload.get("sender_pubkey", "") or payload.get("pubkey_prefix", "")),
        "text": text,
        "path_len": int(payload.get("path_len", 0) or 0),
        "path_hashes": extract_path_hashes(payload.get("path")),
        "snr": float(payload.get("SNR", payload.get("snr", 0.0)) or 0.0),
        "rssi": int(payload.get("rssi", 0) or 0),
    }


def normalize_rx_log(payload: Dict[str, Any]) -> Dict[str, Any]:
    """Normalize a meshcore_py RX_LOG_DATA payload into our NDJSON schema."""
    raw_hex = str(payload.get("payload", payload.get("packet_hex", "")) or "")
    path_len = int(payload.get("path_len", 0) or 0)
    raw_path = payload.get("path")
    hashes = extract_path_hashes(raw_path)
    if raw_hex:
        parsed_hops, parsed_hashes = extract_path_from_packet_hex(raw_hex)
        if parsed_hashes or parsed_hops == 0:
            path_len = parsed_hops
            hashes = parsed_hashes
    elif path_len > 0 and isinstance(raw_path, (bytes, bytearray)) and len(raw_path) % path_len == 0:
        hb = len(raw_path) // path_len
        if hb in (1, 2, 3):
            hashes = extract_path_hashes(raw_path, hash_bytes=hb)
    return {
        "type": "rx_log_data",
        "ts": str(payload.get("ts") or _utc_now()),
        "path_len": path_len,
        "path_hashes": hashes,
        "snr": float(payload.get("SNR", payload.get("snr", 0.0)) or 0.0),
        "rssi": int(payload.get("rssi", 0) or 0),
        "packet_hex": raw_hex,
        "packet_hash": str(payload.get("packet_hash", "")),
    }


def parse_outbound_command(line: str) -> Optional[Dict[str, Any]]:
    """Validate an inbound command line from Go daemon stdin."""
    data = json.loads(line)
    if not isinstance(data, dict):
        return None
    kind = data.get("cmd")
    if kind == "send_channel_msg":
        text = str(data.get("text", "")).strip()
        if not text:
            return None
        return {"cmd": "send_channel_msg", "channel_idx": int(data.get("channel_idx", 0)), "text": text}
    if kind == "poll_repeater":
        pubkey = str(data.get("pubkey", "")).strip().lower()
        if not pubkey:
            return None
        password = str(data.get("password", ""))
        auth_mode = str(data.get("auth_mode", "") or "").strip().lower()
        if auth_mode not in ("acl", "password"):
            auth_mode = "password" if password else "acl"
        return {
            "cmd": "poll_repeater",
            "repeater_id": str(data.get("repeater_id", "")).strip(),
            "pubkey": pubkey,
            "auth_mode": auth_mode,
            "password": "" if auth_mode == "acl" else password,
            "path_mode": str(data.get("path_mode", "direct") or "direct").strip().lower(),
            "path": str(data.get("path", "") or "").strip().lower(),
            "request_id": str(data.get("request_id", "")).strip(),
        }
    return None


def _extract_channel_info(ch_info: Any, fallback_idx: int) -> tuple[int, str]:
    """Extract (channel_idx, channel_name) from a meshcore_py Event, dict, or object."""
    obj = getattr(ch_info, "payload", ch_info)
    raw_idx = None
    name = ""
    if isinstance(obj, dict):
        raw_idx = obj.get("channel_idx")
        name = str(obj.get("channel_name", "") or "").strip()
    else:
        raw_idx = getattr(obj, "channel_idx", None)
        name = str(getattr(obj, "channel_name", "") or "").strip()

    if not name:
        if isinstance(ch_info, dict):
            name = str(ch_info.get("channel_name", "") or "").strip()
            if raw_idx is None:
                raw_idx = ch_info.get("channel_idx")
        else:
            name = str(getattr(ch_info, "channel_name", "") or "").strip()
            if raw_idx is None:
                raw_idx = getattr(ch_info, "channel_idx", None)

    idx = fallback_idx
    if raw_idx is not None:
        try:
            idx = int(raw_idx)
        except (TypeError, ValueError):
            idx = fallback_idx
    return idx, name


def _extract_channel_name(ch_info: Any) -> str:
    """Extract channel_name from a meshcore_py Event, dict, or object."""
    return _extract_channel_info(ch_info, 0)[1]


def _discover_channels(mc: Any) -> Dict[int, str]:
    """Discover real channel names from device by querying indices 0..7."""
    channels: Dict[int, str] = {}
    for idx in range(8):
        try:
            ch_info = mc.commands.get_channel(idx)
            name = _extract_channel_name(ch_info)
            if name:
                channels[idx] = name
        except Exception as exc:
            _log(f"Failed to get channel {idx}: {exc}")

    return channels


async def _discover_channels_async(mc: Any) -> Dict[int, str]:
    """Async channel discovery supporting awaitable meshcore_py get_channel calls."""
    channels: Dict[int, str] = {}
    await asyncio.sleep(0.25)
    failed_zero = False
    for idx in range(8):
        try:
            res = mc.commands.get_channel(idx)
            if inspect.isawaitable(res):
                res = await asyncio.wait_for(res, timeout=2.5)
            real_idx, name = _extract_channel_info(res, idx)
            if name:
                channels[real_idx] = name
        except Exception as exc:
            if idx == 0:
                failed_zero = True
            _log(f"Failed to get channel {idx}: {exc}")

    if failed_zero and 0 not in channels:
        try:
            res = mc.commands.get_channel(0)
            if inspect.isawaitable(res):
                res = await asyncio.wait_for(res, timeout=2.5)
            real_idx, name = _extract_channel_info(res, 0)
            if name:
                channels[real_idx] = name
        except Exception as exc:
            _log(f"Retry failed for channel 0: {exc}")

    _log(f"discovered channels: {channels}")
    return channels


async def _keepalive_loop(
    mc: Any,
    disconnected_ev: asyncio.Event,
    interval_sec: float = 30.0,
    probe_timeout: float = 5.0,
    max_failures: int = 2,
) -> None:
    """Detect silent serial hijacks (e.g. BLE client takeover) and trigger clean exit."""
    failures = 0
    while not disconnected_ev.is_set():
        await asyncio.sleep(interval_sec)
        if disconnected_ev.is_set():
            break
        try:
            res = mc.commands.get_channel(0)
            if inspect.isawaitable(res):
                await asyncio.wait_for(res, timeout=probe_timeout)
            failures = 0
        except Exception as exc:
            failures += 1
            _log(f"radio keepalive probe failed ({failures}/{max_failures}): {exc}")
            if failures >= max_failures:
                _log("radio keepalive failed; disconnecting")
                disconnected_ev.set()
                break


async def _open_stdin_reader(loop: asyncio.AbstractEventLoop) -> tuple[Optional[asyncio.StreamReader], Any]:
    """Attach an async StreamReader to stdin pipe when supported, else fall back to executor."""
    try:
        reader = asyncio.StreamReader()
        protocol = asyncio.StreamReaderProtocol(reader)
        transport, _ = await loop.connect_read_pipe(lambda: protocol, sys.stdin)
        return reader, transport
    except (OSError, NotImplementedError, ValueError):
        return None, None


def _next_stdin_waitable(loop: asyncio.AbstractEventLoop, reader: Optional[asyncio.StreamReader]) -> asyncio.Future[Any]:
    """Return a waitable Future/Task for reading one stdin line cleanly without Future/create_task bugs."""
    if reader is not None:
        return asyncio.create_task(reader.readline())
    return loop.run_in_executor(None, sys.stdin.readline)


async def _run_bridge(args: argparse.Namespace) -> int:
    try:
        from meshcore import MeshCore, EventType
    except ImportError as exc:
        _log(f"meshcore_py not installed ({exc}); install bridge/requirements.txt")
        _emit({"type": "status", "ts": _utc_now(), "status": "missing_dependency"})
        return 2

    if args.serial:
        mc = await MeshCore.create_serial(args.serial, baudrate=args.baud, auto_reconnect=False)
    elif args.ble:
        mc = await MeshCore.create_ble(args.ble)
    elif args.tcp:
        host, port_s = args.tcp.rsplit(":", 1)
        mc = await MeshCore.create_tcp(host, int(port_s))
    else:
        _log("Specify one of --serial, --ble, or --tcp")
        return 2

    if mc is None:
        _log("MeshCore companion handshake failed (no response from radio)")
        _emit({"type": "status", "ts": _utc_now(), "status": "disconnected"})
        return 1

    channel_map: Dict[int, str] = await _discover_channels_async(mc)
    self_info = getattr(mc, "self_info", {}) or {}
    _log(f"connected to {self_info.get('name', 'unknown')}")
    _emit({
        "type": "self_info",
        "ts": _utc_now(),
        "bot_name": str(self_info.get("name", "")),
        "bot_pubkey": str(self_info.get("public_key", "")),
        "channels": [{"idx": k, "name": v} for k, v in sorted(channel_map.items())],
    })
    _emit({"type": "status", "ts": _utc_now(), "status": "connected"})

    contacts = await _fetch_contacts_async(mc)
    if contacts:
        _log(f"synced {len(contacts)} contacts")
        _emit({"type": "nodes_sync", "ts": _utc_now(), "nodes": contacts})
    await _sync_radio_time_async(mc)

    disconnected_ev = asyncio.Event()

    def on_chan(event: Any) -> None:
        _emit(normalize_channel_msg(getattr(event, "payload", {}) or {}, channel_map))

    def on_rx(event: Any) -> None:
        _emit(normalize_rx_log(getattr(event, "payload", {}) or {}))

    def on_advert(event: Any) -> None:
        norm = _normalize_node_payload(getattr(event, "payload", {}) or {})
        if norm:
            _emit({
                "type": "advert",
                "ts": _utc_now(),
                "bot_pubkey": norm["public_key"],
                "bot_name": norm["name"],
                "lat": norm["lat"],
                "lon": norm["lon"],
                "node_type": norm["node_type"],
            })

    def on_disc(_event: Any) -> None:
        _log("radio disconnected event received")
        disconnected_ev.set()

    mc.subscribe(EventType.CHANNEL_MSG_RECV, on_chan)
    if hasattr(EventType, "RX_LOG_DATA"):
        mc.subscribe(EventType.RX_LOG_DATA, on_rx)
    if hasattr(EventType, "NEW_CONTACT"):
        mc.subscribe(EventType.NEW_CONTACT, on_advert)
    if hasattr(EventType, "ADVERTISEMENT"):
        mc.subscribe(EventType.ADVERTISEMENT, on_advert)
    if hasattr(EventType, "DISCONNECTED"):
        mc.subscribe(EventType.DISCONNECTED, on_disc)
    await mc.start_auto_message_fetching()

    loop = asyncio.get_running_loop()
    stdin_reader, stdin_transport = await _open_stdin_reader(loop)
    keepalive_task = asyncio.create_task(_keepalive_loop(mc, disconnected_ev))
    poll_lock = asyncio.Lock()
    logged_in_keys: set[str] = set()
    poll_tasks: set[asyncio.Task[Any]] = set()
    exit_code = 0
    try:
        disc_task = asyncio.create_task(disconnected_ev.wait())
        while not disconnected_ev.is_set():
            read_waitable = _next_stdin_waitable(loop, stdin_reader)
            done, _ = await asyncio.wait({read_waitable, disc_task}, return_when=asyncio.FIRST_COMPLETED)
            if disc_task in done:
                if not read_waitable.done():
                    read_waitable.cancel()
                exit_code = 1
                break
            raw_line = read_waitable.result()
            line = raw_line.decode("utf-8", errors="replace") if isinstance(raw_line, (bytes, bytearray)) else raw_line
            if not line:
                break
            try:
                cmd = parse_outbound_command(line)
                if cmd and cmd["cmd"] == "send_channel_msg":
                    await mc.commands.send_chan_msg(cmd["channel_idx"], cmd["text"])
                elif cmd and cmd["cmd"] == "poll_repeater":
                    task = asyncio.create_task(
                        poll_repeater_async(mc, cmd, logged_in_keys, poll_lock, _emit, _log)
                    )
                    poll_tasks.add(task)
                    task.add_done_callback(poll_tasks.discard)
            except Exception as exc:
                _log(f"command error: {exc}")
        if not disc_task.done():
            disc_task.cancel()
    finally:
        disconnected_ev.set()
        for pt in list(poll_tasks):
            pt.cancel()
        if stdin_transport is not None:
            stdin_transport.close()
        keepalive_task.cancel()
        try:
            await keepalive_task
        except asyncio.CancelledError:
            pass
        await mc.disconnect()
    return exit_code


def main() -> int:
    parser = argparse.ArgumentParser(description="MeshCore companion NDJSON stdio bridge")
    parser.add_argument("--serial", default="", help="USB serial port (e.g. /dev/ttyUSB0)")
    parser.add_argument("--baud", type=int, default=115200, help="Serial baud rate")
    parser.add_argument("--ble", default="", help="BLE device address or name")
    parser.add_argument("--tcp", default="", help="TCP companion host:port")
    args = parser.parse_args()
    return asyncio.run(_run_bridge(args))


if __name__ == "__main__":
    raise SystemExit(main())
