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
from datetime import datetime, timezone
from typing import Any, Dict, List, Optional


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
    return {
        "type": "rx_log_data",
        "ts": str(payload.get("ts") or _utc_now()),
        "path_len": int(payload.get("path_len", 0) or 0),
        "path_hashes": extract_path_hashes(payload.get("path")),
        "snr": float(payload.get("SNR", payload.get("snr", 0.0)) or 0.0),
        "rssi": int(payload.get("rssi", 0) or 0),
        "packet_hex": raw_hex,
        "packet_hash": str(payload.get("packet_hash", "")),
    }


def parse_outbound_command(line: str) -> Optional[Dict[str, Any]]:
    """Validate an inbound command line from Go daemon stdin."""
    data = json.loads(line)
    if not isinstance(data, dict) or data.get("cmd") != "send_channel_msg":
        return None
    text = str(data.get("text", "")).strip()
    if not text:
        return None
    return {"cmd": "send_channel_msg", "channel_idx": int(data.get("channel_idx", 0)), "text": text}


def _extract_channel_name(ch_info: Any) -> str:
    """Extract channel_name from a meshcore_py Event, dict, or object."""
    obj = getattr(ch_info, "payload", ch_info)
    if isinstance(obj, dict):
        return str(obj.get("channel_name", "")).strip()
    name = getattr(obj, "channel_name", "")
    if name:
        return str(name).strip()
    if isinstance(ch_info, dict):
        return str(ch_info.get("channel_name", "")).strip()
    return str(getattr(ch_info, "channel_name", "") or "").strip()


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
    for idx in range(8):
        try:
            res = mc.commands.get_channel(idx)
            if inspect.isawaitable(res):
                res = await asyncio.wait_for(res, timeout=2.0)
            name = _extract_channel_name(res)
            if name:
                channels[idx] = name
        except Exception as exc:
            _log(f"Failed to get channel {idx}: {exc}")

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
    })
    _emit({"type": "status", "ts": _utc_now(), "status": "connected"})

    disconnected_ev = asyncio.Event()

    def on_chan(event: Any) -> None:
        _emit(normalize_channel_msg(getattr(event, "payload", {}) or {}, channel_map))

    def on_rx(event: Any) -> None:
        _emit(normalize_rx_log(getattr(event, "payload", {}) or {}))

    def on_disc(_event: Any) -> None:
        _log("radio disconnected event received")
        disconnected_ev.set()

    mc.subscribe(EventType.CHANNEL_MSG_RECV, on_chan)
    if hasattr(EventType, "RX_LOG_DATA"):
        mc.subscribe(EventType.RX_LOG_DATA, on_rx)
    if hasattr(EventType, "DISCONNECTED"):
        mc.subscribe(EventType.DISCONNECTED, on_disc)
    await mc.start_auto_message_fetching()

    loop = asyncio.get_running_loop()
    keepalive_task = asyncio.create_task(_keepalive_loop(mc, disconnected_ev))
    exit_code = 0
    try:
        disc_task = asyncio.create_task(disconnected_ev.wait())
        while not disconnected_ev.is_set():
            read_task = asyncio.create_task(loop.run_in_executor(None, sys.stdin.readline))
            done, _ = await asyncio.wait({read_task, disc_task}, return_when=asyncio.FIRST_COMPLETED)
            if disc_task in done:
                if not read_task.done():
                    read_task.cancel()
                exit_code = 1
                break
            line = read_task.result()
            if not line:
                break
            try:
                cmd = parse_outbound_command(line)
                if cmd:
                    await mc.commands.send_chan_msg(cmd["channel_idx"], cmd["text"])
            except Exception as exc:
                _log(f"command error: {exc}")
        if not disc_task.done():
            disc_task.cancel()
    finally:
        disconnected_ev.set()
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
