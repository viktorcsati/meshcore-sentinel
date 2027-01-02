"""Asynchronous remote repeater authentication, status, and CayenneLPP telemetry poller."""

import asyncio
import inspect
from datetime import datetime, timezone
from typing import Any, Callable, Dict, Optional


def _utc_now() -> str:
    return datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")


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
            log_fn(f"polling repeater {repeater_id} (contact_found={is_contact} out_path_len={out_path_len})")

            cmds = getattr(mc, "commands", None)
            if cmds is None:
                raise RuntimeError("meshcore commands interface unavailable")

            if password and pubkey not in logged_in_keys:
                login_res = await _maybe_await(cmds.send_login_sync(contact, password, timeout=15), timeout=18.0)
                if login_res is None and is_contact and isinstance(out_path_len, int) and out_path_len > 0:
                    reset_fn = getattr(cmds, "reset_path", None)
                    if callable(reset_fn):
                        log_fn(f"repeater {repeater_id} login timed out on {out_path_len}-hop path; resetting path and retrying once")
                        try:
                            await _maybe_await(reset_fn(contact), timeout=5.0)
                        except Exception as exc:
                            log_fn(f"repeater {repeater_id} reset_path warning: {exc}")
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
