"""Asynchronous remote repeater authentication, status, and CayenneLPP telemetry poller."""

import asyncio
import inspect
import re
from datetime import datetime, timezone
from typing import Any, Callable, Dict, Optional


def _utc_now() -> str:
    return datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")


def parse_custom_path(raw: str) -> tuple[str, int, str]:
    """Parse 1-, 2-, or 3-byte hex hop prefixes into (concat_hex, path_hash_mode, canonical_hops)."""
    tokens = [tok.strip().lower() for tok in re.split(r"[\s,;>]+", (raw or "").strip()) if tok.strip()]
    if not tokens:
        raise ValueError("custom path requires at least one hex hop prefix")
    hop_len = 0
    total_bytes = 0
    for tok in tokens:
        if len(tok) not in (2, 4, 6) or not all(ch in "0123456789abcdef" for ch in tok):
            raise ValueError(f"invalid hop prefix {tok!r}: expected 2, 4, or 6 hex characters")
        if hop_len == 0:
            hop_len = len(tok)
        elif len(tok) != hop_len:
            raise ValueError(f"inconsistent hop prefix widths ({hop_len} vs {len(tok)} hex chars)")
        total_bytes += len(tok) // 2
    if total_bytes > 64:
        raise ValueError(f"custom path exceeds 64-byte MeshCore limit ({total_bytes} bytes)")
    return "".join(tokens), (hop_len // 2) - 1, ",".join(tokens)


async def _apply_repeater_path(
    cmds: Any,
    contact: Any,
    path_mode: str,
    raw_path: str,
    repeater_id: str,
    log_fn: Callable[[str], None],
) -> tuple[str, str]:
    """Enforce direct (0-hop), custom, flood, or untouched radio-cached RF path before polling."""
    mode = (path_mode or "direct").strip().lower()
    is_contact = isinstance(contact, dict)

    if mode == "direct":
        if is_contact and (contact.get("out_path_len") != 0 or str(contact.get("out_path") or "") != ""):
            change_fn = getattr(cmds, "change_contact_path", None)
            if callable(change_fn):
                log_fn(f"repeater {repeater_id}: forcing direct 0-hop path (was out_path_len={contact.get('out_path_len')})")
                await _maybe_await(change_fn(contact, "", path_hash_mode=0), timeout=5.0)
        return "direct", ""

    if mode == "custom":
        hex_path, hash_mode, canonical = parse_custom_path(raw_path)
        hop_count = len(hex_path) // (2 * (hash_mode + 1))
        if is_contact and (
            contact.get("out_path_len") != hop_count
            or str(contact.get("out_path") or "").lower() != hex_path
            or contact.get("out_path_hash_mode") != hash_mode
        ):
            change_fn = getattr(cmds, "change_contact_path", None)
            if callable(change_fn):
                log_fn(f"repeater {repeater_id}: applying custom path {canonical} (mode={hash_mode})")
                await _maybe_await(change_fn(contact, hex_path, path_hash_mode=hash_mode), timeout=5.0)
        return "custom", canonical

    if mode == "flood":
        if is_contact and contact.get("out_path_len") != -1:
            reset_fn = getattr(cmds, "reset_path", None)
            if callable(reset_fn):
                log_fn(f"repeater {repeater_id}: setting flood routing path")
                await _maybe_await(reset_fn(contact), timeout=5.0)
        return "flood", ""

    if is_contact:
        opl = contact.get("out_path_len")
        op = str(contact.get("out_path") or "").lower()
        if opl == 0:
            return "radio", ""
        if opl == -1:
            return "radio", "flood"
        if isinstance(opl, int) and opl > 0 and op:
            return "radio", op
    return "radio", ""


def extract_lpp_telemetry(lpp_list: Any) -> Dict[str, Any]:
    """Extract normalized temperature, voltage, humidity, and barometer values from CayenneLPP JSON."""
    out: Dict[str, Any] = {}
    if not isinstance(lpp_list, list):
        return out
    for item in lpp_list:
        if not isinstance(item, dict):
            continue
        typ = str(item.get("type", "")).strip().lower()
        val = item.get("value")
        try:
            num = float(val)
        except (TypeError, ValueError):
            continue
        if typ == "temperature" and "temp_c" not in out:
            out["temp_c"] = round(num, 2)
        elif typ == "voltage" and "voltage_v" not in out:
            out["voltage_v"] = round(num, 3)
        elif typ in ("humidity", "relative humidity") and "humidity_pct" not in out:
            out["humidity_pct"] = round(num, 1)
        elif typ in ("barometer", "pressure") and "pressure_hpa" not in out:
            out["pressure_hpa"] = round(num, 2)
    return out


async def _maybe_await(res: Any, timeout: float = 15.0) -> Any:
    if inspect.isawaitable(res):
        return await asyncio.wait_for(res, timeout=timeout)
    return res


def _resolve_contact(mc: Any, pubkey: str) -> Any:
    getter = getattr(mc, "get_contact_by_key_prefix", None)
    if callable(getter):
        for plen in (12, 8, 6):
            if len(pubkey) >= plen:
                c = getter(pubkey[:plen])
                if c is not None:
                    return c
    return pubkey


async def _ensure_contact(mc: Any, pubkey: str) -> Any:
    c = _resolve_contact(mc, pubkey)
    if c != pubkey:
        return c
    ensure = getattr(mc, "ensure_contacts", None)
    if callable(ensure):
        try:
            await _maybe_await(ensure(), timeout=10.0)
        except Exception:
            pass
        return _resolve_contact(mc, pubkey)
    return pubkey


async def poll_repeater_async(
    mc: Any,
    cmd: Dict[str, Any],
    logged_in_keys: set[str],
    poll_lock: asyncio.Lock,
    emit_fn: Callable[[Dict[str, Any]], None],
    log_fn: Callable[[str], None],
) -> None:
    """Authenticate if needed and fetch binary status + CayenneLPP telemetry from a repeater."""
    repeater_id = str(cmd.get("repeater_id", "")).strip()
    pubkey = str(cmd.get("pubkey", "")).strip().lower()
    password = str(cmd.get("password", ""))
    auth_mode = str(cmd.get("auth_mode", "") or "").strip().lower()
    if auth_mode not in ("acl", "password"):
        auth_mode = "password" if password else "acl"
    if auth_mode == "acl":
        password = ""
    path_mode = str(cmd.get("path_mode", "direct") or "direct").strip().lower()
    raw_path = str(cmd.get("path", "") or "").strip()
    request_id = str(cmd.get("request_id", ""))

    event: Dict[str, Any] = {
        "type": "repeater_telemetry",
        "ts": _utc_now(),
        "repeater_id": repeater_id,
        "pubkey": pubkey,
        "ok": False,
    }
    if request_id:
        event["request_id"] = request_id

    if not pubkey:
        event["error"] = "missing repeater pubkey"
        emit_fn(event)
        return

    async with poll_lock:
        try:
            contact = await _ensure_contact(mc, pubkey)
            is_contact = isinstance(contact, dict)
            out_path_len = contact.get("out_path_len") if is_contact else None
            out_path = str(contact.get("out_path") or "") if is_contact else ""
            log_fn(
                f"polling repeater {repeater_id} (contact_found={is_contact} auth_mode={auth_mode} path_mode={path_mode} out_path_len={out_path_len} out_path={out_path})"
            )

            cmds = getattr(mc, "commands", None)
            if cmds is None:
                raise RuntimeError("meshcore commands interface unavailable")

            route_mode, route_path = await _apply_repeater_path(cmds, contact, path_mode, raw_path, repeater_id, log_fn)
            event["route_mode"] = route_mode
            if route_path:
                event["route_path"] = route_path

            status = None
            if auth_mode == "acl":
                logged_in_keys.discard(pubkey)
                status = await _maybe_await(cmds.req_status_sync(contact, timeout=15), timeout=18.0)
                if status is None:
                    log_fn(f"repeater {repeater_id}: direct ACL status timed out; trying empty-password ACL login once")
                    login_res = await _maybe_await(cmds.send_login_sync(contact, "", timeout=15), timeout=18.0)
                    if login_res is not None:
                        status = await _maybe_await(cmds.req_status_sync(contact, timeout=15), timeout=18.0)
            else:
                if password and pubkey not in logged_in_keys:
                    login_res = await _maybe_await(cmds.send_login_sync(contact, password, timeout=15), timeout=18.0)
                    if login_res is None:
                        logged_in_keys.discard(pubkey)
                        raise RuntimeError("repeater login failed or timed out")
                    logged_in_keys.add(pubkey)

                status = await _maybe_await(cmds.req_status_sync(contact, timeout=15), timeout=18.0)
                if status is None and password:
                    # Cached session may have expired on repeater; re-authenticate once and retry.
                    logged_in_keys.discard(pubkey)
                    login_res = await _maybe_await(cmds.send_login_sync(contact, password, timeout=15), timeout=18.0)
                    if login_res is not None:
                        logged_in_keys.add(pubkey)
                        status = await _maybe_await(cmds.req_status_sync(contact, timeout=15), timeout=18.0)

            lpp: Any = None
            req_telem = getattr(cmds, "req_telemetry_sync", None)
            if callable(req_telem):
                try:
                    lpp = await _maybe_await(req_telem(contact, timeout=15), timeout=18.0)
                except Exception as exc:
                    log_fn(f"repeater {repeater_id} telemetry warning: {exc}")

            parsed_lpp = extract_lpp_telemetry(lpp)
            if isinstance(status, dict):
                if status.get("bat") is not None:
                    event["battery_mv"] = int(status["bat"])
                if status.get("uptime") is not None:
                    event["uptime_sec"] = int(status["uptime"])
                if status.get("noise_floor") is not None:
                    event["noise_floor"] = int(status["noise_floor"])
                if status.get("last_rssi") is not None:
                    event["last_rssi"] = int(status["last_rssi"])
                if status.get("last_snr") is not None:
                    event["last_snr"] = float(status["last_snr"])
                if status.get("tx_queue_len") is not None:
                    event["tx_queue_len"] = int(status["tx_queue_len"])
                if status.get("nb_recv") is not None:
                    event["nb_recv"] = int(status["nb_recv"])
                if status.get("nb_sent") is not None:
                    event["nb_sent"] = int(status["nb_sent"])
                if status.get("airtime") is not None:
                    event["airtime_sec"] = int(status["airtime"])
                if status.get("rx_airtime") is not None:
                    event["rx_airtime_sec"] = int(status["rx_airtime"])

            event.update(parsed_lpp)
            if "battery_mv" not in event and "voltage_v" in parsed_lpp:
                event["battery_mv"] = int(round(parsed_lpp["voltage_v"] * 1000))
            if event.get("battery_mv", 0) <= 0 and "temp_c" not in event:
                raise RuntimeError("no status or telemetry response received from repeater")

            event["ok"] = True
        except Exception as exc:
            log_fn(f"repeater {repeater_id} poll failed: {exc}")
            event["error"] = str(exc)

    emit_fn(event)
