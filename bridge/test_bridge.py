import asyncio
import json
import unittest

import meshcore_bridge as bridge


class TestMeshcoreBridge(unittest.TestCase):
    def test_normalize_channel_msg_splits_sender_and_2b_path(self):
        ev = bridge.normalize_channel_msg({
            "channel_idx": 1,
            "sender_timestamp": 1735456656,
            "text": "Vook: ping",
            "path_len": 2,
            "path": bytes.fromhex("a1b2c3d4"),
            "SNR": 5.5,
            "rssi": -102,
        }, {1: "#ping"})
        self.assertEqual(ev["type"], "channel_msg")
        self.assertEqual(ev["sender_timestamp"], 1735456656)
        self.assertEqual(ev["channel_name"], "#ping")
        self.assertEqual(ev["sender"], "Vook")
        self.assertEqual(ev["text"], "ping")
        self.assertEqual(ev["path_hashes"], ["a1b2", "c3d4"])
        self.assertEqual(ev["snr"], 5.5)
        self.assertEqual(ev["rssi"], -102)

        ev_no_ts = bridge.normalize_channel_msg({"channel_idx": 0, "text": "Bob: hi"}, {0: "Public"})
        self.assertEqual(ev_no_ts["sender_timestamp"], 0)

    def test_normalize_rx_log_handles_hex_string(self):
        ev = bridge.normalize_rx_log({
            "path_len": 3,
            "path": "112233445566",
            "snr": -1.5,
            "rssi": -115,
            "payload": "deadbeef",
        })
        self.assertEqual(ev["type"], "rx_log_data")
        self.assertEqual(ev["path_hashes"], ["1122", "3344", "5566"])
        self.assertEqual(ev["packet_hex"], "deadbeef")

    def test_extract_path_from_packet_hex_1b_2b_and_transport(self):
        # 1-byte hash_size (flags>>6 == 0, hop_count == 2 -> '02')
        h1, hashes1 = bridge.extract_path_from_packet_hex("1102b6e7deadbeef")
        self.assertEqual((h1, hashes1), (2, ["b6", "e7"]))

        # 2-byte hash_size (flags>>6 == 1, hop_count == 3 -> '43')
        h2, hashes2 = bridge.extract_path_from_packet_hex("1143aabbccddeeff9988")
        self.assertEqual((h2, hashes2), (3, ["aabb", "ccdd", "eeff"]))

        # route==0 (transport flood, skips 4-byte transport codes before plen_byte '42')
        h3, hashes3 = bridge.extract_path_from_packet_hex("00e4dc000042ab03598bdead")
        self.assertEqual((h3, hashes3), (2, ["ab03", "598b"]))

        rx = bridge.normalize_rx_log({"payload": "1102b6e7dead", "path_len": 99, "path": b"\xb6\xe7"})
        self.assertEqual(rx["path_len"], 2)
        self.assertEqual(rx["path_hashes"], ["b6", "e7"])

    def test_parse_outbound_command(self):
        cmd = bridge.parse_outbound_command(json.dumps({
            "cmd": "send_channel_msg",
            "channel_idx": 1,
            "text": "Pong @Vook | 0h direct | SNR +8.0dB RSSI -80",
        }))
        self.assertIsNotNone(cmd)
        self.assertEqual(cmd["channel_idx"], 1)
        self.assertIsNone(bridge.parse_outbound_command('{"cmd":"unknown","text":"hi"}'))
        self.assertIsNone(bridge.parse_outbound_command('{"cmd":"send_channel_msg","text":"   "}'))

class TestDiscoverChannels(unittest.TestCase):
    def test_all_slots_return_names(self):
        class MockCommands:
            def get_channel(self, idx):
                return {"channel_name": f"chan{idx}"}
        
        class MockMC:
            commands = MockCommands()
        
        result = bridge._discover_channels(MockMC())
        self.assertEqual(len(result), 8)
        for i in range(8):
            self.assertEqual(result[i], f"chan{i}")

    def test_some_slots_raise_exceptions(self):
        class MockCommands:
            def get_channel(self, idx):
                if idx in [1, 3]:
                    raise ValueError("slot error")
                return {"channel_name": f"ch{idx}"}
        
        class MockMC:
            commands = MockCommands()
        
        result = bridge._discover_channels(MockMC())
        self.assertEqual(len(result), 6)
        self.assertNotIn(1, result)
        self.assertNotIn(3, result)

    def test_some_slots_return_empty_or_whitespace(self):
        class MockCommands:
            def get_channel(self, idx):
                if idx == 0:
                    return {"channel_name": ""}
                elif idx == 2:
                    return {"channel_name": "   "}
                else:
                    return {"channel_name": f"ch{idx}"}
        
        class MockMC:
            commands = MockCommands()
        
        result = bridge._discover_channels(MockMC())
        self.assertEqual(len(result), 6)
        self.assertNotIn(0, result)
        self.assertNotIn(2, result)

    def test_mixed_scenario_with_ping_at_index_2(self):
        class MockCommands:
            def get_channel(self, idx):
                if idx == 2:
                    return {"channel_name": "#ping"}
                elif idx == 5:
                    raise RuntimeError("timeout")
                else:
                    return {"channel_name": f"ch{idx}"}
        
        class MockMC:
            commands = MockCommands()
        
        result = bridge._discover_channels(MockMC())
        self.assertEqual(result[2], "#ping")
        self.assertNotIn(5, result)
        self.assertEqual(len(result), 7)

    def test_all_slots_error_returns_empty_dict(self):
        class MockCommands:
            def get_channel(self, idx):
                raise Exception("device offline")
        
        class MockMC:
            commands = MockCommands()
        
        result = bridge._discover_channels(MockMC())
        self.assertEqual(result, {})

    def test_normalization_strips_whitespace(self):
        class MockCommands:
            def get_channel(self, idx):
                if idx == 0:
                    return {"channel_name": "  #ping  "}
                elif idx == 1:
                    return {"channel_name": "\tmain\n"}
                else:
                    return {"channel_name": f"ch{idx}"}
        
        class MockMC:
            commands = MockCommands()
        
        result = bridge._discover_channels(MockMC())
        self.assertEqual(result[0], "#ping")
        self.assertEqual(result[1], "main")

    def test_channel_lookup_uses_real_names_in_events(self):
        channel_map = {2: "#ping", 5: "local"}
        
        ev = bridge.normalize_channel_msg({
            "channel_idx": 2,
            "text": "test message",
        }, channel_map)
        self.assertEqual(ev["channel_name"], "#ping")
        
        ev = bridge.normalize_channel_msg({
            "channel_idx": 5,
            "text": "another test",
        }, channel_map)
        self.assertEqual(ev["channel_name"], "local")
        
        ev = bridge.normalize_channel_msg({
            "channel_idx": 99,
            "text": "unknown channel",
        }, channel_map)
        self.assertEqual(ev["channel_name"], "ch99")

    def test_handles_object_style_channel_info(self):
        class ChannelInfo:
            def __init__(self, name):
                self.channel_name = name
        
        class MockCommands:
            def get_channel(self, idx):
                if idx == 0:
                    return ChannelInfo("#ping")
                elif idx == 1:
                    return ChannelInfo("main")
                else:
                    raise Exception("not found")
        
        class MockMC:
            commands = MockCommands()
        
        result = bridge._discover_channels(MockMC())
        self.assertEqual(result[0], "#ping")
        self.assertEqual(result[1], "main")
        self.assertEqual(len(result), 2)

    def test_discover_channels_async_handles_meshcore_event_payload(self):
        class EventObj:
            def __init__(self, idx, name):
                self.payload = {"channel_idx": idx, "channel_name": name}

        class MockAsyncCommands:
            async def get_channel(self, idx):
                if idx == 0:
                    return EventObj(0, "Public")
                if idx == 5:
                    return EventObj(5, "#ping")
                return EventObj(idx, "")

        class MockMC:
            commands = MockAsyncCommands()

        result = asyncio.run(bridge._discover_channels_async(MockMC()))
        self.assertEqual(result, {0: "Public", 5: "#ping"})

    def test_extract_channel_info_prefers_payload_idx_over_fallback(self):
        class EventObj:
            def __init__(self, idx, name):
                self.payload = {"channel_idx": idx, "channel_name": name}

        # Simulates delayed slot 0 reply arriving when loop queried fallback_idx=1.
        idx, name = bridge._extract_channel_info(EventObj(0, "Public"), 1)
        self.assertEqual((idx, name), (0, "Public"))

        class ShiftedCommands:
            async def get_channel(self, idx):
                if idx == 0:
                    raise TimeoutError("initial settle")
                if idx == 1:
                    return EventObj(0, "Public")
                if idx == 6:
                    return EventObj(5, "#ping")
                return EventObj(idx, "")

        class MockMC:
            commands = ShiftedCommands()

        result = asyncio.run(bridge._discover_channels_async(MockMC()))
        self.assertEqual(result, {0: "Public", 5: "#ping"})

    def test_next_stdin_waitable_handles_stream_eof_and_executor_future(self):
        async def run_test():
            loop = asyncio.get_running_loop()
            reader = asyncio.StreamReader()
            reader.feed_data(b'{"cmd":"send_channel_msg","channel_idx":5,"text":"hi"}\n')
            reader.feed_eof()

            w1 = bridge._next_stdin_waitable(loop, reader)
            done1, _ = await asyncio.wait({w1}, timeout=1.0)
            self.assertIn(w1, done1)
            self.assertEqual(w1.result().decode("utf-8").strip(), '{"cmd":"send_channel_msg","channel_idx":5,"text":"hi"}')

            # EOF yields empty bytes cleanly.
            w2 = bridge._next_stdin_waitable(loop, reader)
            done2, _ = await asyncio.wait({w2}, timeout=1.0)
            self.assertIn(w2, done2)
            self.assertEqual(w2.result(), b"")

            # Executor fallback (reader=None) returns waitable Future directly without TypeError.
            disc_ev = asyncio.Event()
            disc_ev.set()
            disc_task = asyncio.create_task(disc_ev.wait())
            orig_stdin = bridge.sys.stdin
            try:
                import io
                bridge.sys.stdin = io.StringIO("line\n")
                w3 = bridge._next_stdin_waitable(loop, None)
                done3, _ = await asyncio.wait({w3, disc_task}, return_when=asyncio.FIRST_COMPLETED)
                self.assertTrue(len(done3) >= 1)
                if not w3.done():
                    w3.cancel()
            finally:
                bridge.sys.stdin = orig_stdin

        asyncio.run(run_test())

    def test_keepalive_sets_disconnected_after_two_failures(self):
        class FailingCommands:
            async def get_channel(self, idx):
                raise TimeoutError("radio busy in BLE session")

        class MockMC:
            commands = FailingCommands()

        async def run_test():
            ev = asyncio.Event()
            await bridge._keepalive_loop(MockMC(), ev, interval_sec=0.001, probe_timeout=0.05, max_failures=2)
            return ev.is_set()

        self.assertTrue(asyncio.run(run_test()))

    def test_fetch_contacts_async_normalizes_nodes(self):
        class ContactMC:
            class Commands:
                async def get_contacts(self):
                    class Res:
                        payload = {
                            "810de991aa": {"adv_name": "Grand Hotel Savoy", "adv_lat": 47.49, "adv_lon": 19.07, "type": 2},
                        }
                    return Res()
            commands = Commands()

        nodes = asyncio.run(bridge._fetch_contacts_async(ContactMC()))
        self.assertEqual(len(nodes), 1)
        self.assertEqual(nodes[0]["name"], "Grand Hotel Savoy")
        self.assertEqual(nodes[0]["node_type"], 2)

    def test_repeater_poll_commands_lpp_and_session_cache(self):
        import repeater_poller as poller

        cmd = bridge.parse_outbound_command(json.dumps({
            "cmd": "poll_repeater",
            "repeater_id": "furedi",
            "pubkey": "11447E5798DD9778",
            "password": "secret",
            "request_id": "req-1",
        }))
        self.assertIsNotNone(cmd)
        self.assertEqual(cmd["cmd"], "poll_repeater")
        self.assertEqual(cmd["pubkey"], "11447e5798dd9778")

        parsed = bridge.extract_lpp_telemetry([
            {"channel": 1, "type": "voltage", "value": 3.87},
            {"channel": 1, "type": "temperature", "value": 14.2},
            {"channel": 1, "type": "humidity", "value": 51.0},
        ])
        self.assertEqual(parsed["voltage_v"], 3.87)
        self.assertEqual(parsed["temp_c"], 14.2)
        self.assertEqual(parsed["humidity_pct"], 51.0)

        class MockMC:
            def __init__(self):
                self.logins = 0
                self.expire_once = False
                self.commands = self

            def get_contact_by_key_prefix(self, prefix):
                return {"public_key": "11447e5798dd9778"}

            async def send_login_sync(self, contact, pwd, timeout=15):
                self.logins += 1
                return {"permissions": 1}

            async def req_status_sync(self, contact, timeout=15):
                if self.expire_once:
                    self.expire_once = False
                    return None
                return {
                    "bat": 3892,
                    "uptime": 12000,
                    "noise_floor": -108,
                    "last_rssi": -84,
                    "last_snr": 10.5,
                    "nb_recv": 500,
                    "nb_sent": 420,
                    "airtime": 900,
                    "rx_airtime": 750,
                }

            async def req_telemetry_sync(self, contact, timeout=15):
                return [{"channel": 1, "type": "temperature", "value": 9.6}, {"channel": 1, "type": "voltage", "value": 3.89}]

        async def run_test():
            mc = MockMC()
            lock = asyncio.Lock()
            logged = set()
            emitted = []
            logs = []

            await poller.poll_repeater_async(mc, cmd, logged, lock, emitted.append, logs.append)
            await poller.poll_repeater_async(mc, cmd, logged, lock, emitted.append, logs.append)
            # Cached session -> only 1 login for 2 polls.
            self.assertEqual(mc.logins, 1)
            self.assertTrue(emitted[0]["ok"])
            self.assertEqual(emitted[0]["battery_mv"], 3892)
            self.assertEqual(emitted[0]["temp_c"], 9.6)

            # Simulate session expiry -> retries login once.
            mc.expire_once = True
            await poller.poll_repeater_async(mc, cmd, logged, lock, emitted.append, logs.append)
            self.assertEqual(mc.logins, 2)
            self.assertTrue(emitted[2]["ok"])
            for ev in emitted:
                self.assertNotIn("secret", json.dumps(ev))

        asyncio.run(run_test())

    def test_sync_radio_time_async_handles_ok_and_errors(self):
        class OkMC:
            def __init__(self):
                self.ts = None
                self.commands = self

            async def set_time(self, val):
                self.ts = val
                return {"ok": True}

        class FailMC:
            class Commands:
                async def set_time(self, val):
                    raise RuntimeError("serial busy")
            commands = Commands()

        ok_mc = OkMC()
        asyncio.run(bridge._sync_radio_time_async(ok_mc))
        self.assertIsNotNone(ok_mc.ts)
        self.assertGreater(ok_mc.ts, 1700000000)

        # Missing or failing set_time must not raise.
        asyncio.run(bridge._sync_radio_time_async(FailMC()))
        asyncio.run(bridge._sync_radio_time_async(object()))

    def test_repeater_poll_enforces_direct_custom_flood_and_radio_paths(self):
        import repeater_poller as poller

        # 1) parse_custom_path supports 1B, 2B, 3B uniform hops and rejects invalid/mixed widths.
        self.assertEqual(poller.parse_custom_path("AB, CD"), ("abcd", 0, "ab,cd"))
        self.assertEqual(poller.parse_custom_path("598B > e737"), ("598be737", 1, "598b,e737"))
        self.assertEqual(poller.parse_custom_path("11447e"), ("11447e", 2, "11447e"))
        for bad_path in ("", "zzzz", "ab,598b"):
            with self.assertRaises(ValueError):
                poller.parse_custom_path(bad_path)

        class PathTrackingMC:
            def __init__(self, initial_len=2, initial_path="598be737", fail_login=False):
                self.contact = {
                    "public_key": "11447e5798dd9778",
                    "out_path_len": initial_len,
                    "out_path": initial_path,
                    "out_path_hash_mode": 1,
                }
                self.fail_login = fail_login
                self.changed_calls = []
                self.reset_calls = 0
                self.commands = self

            def get_contact_by_key_prefix(self, prefix):
                return self.contact

            async def change_contact_path(self, contact, path, path_hash_mode=None):
                self.changed_calls.append((path, path_hash_mode))
                contact["out_path"] = path
                contact["out_path_hash_mode"] = path_hash_mode
                contact["out_path_len"] = 0 if path == "" else len(path) // (2 * (path_hash_mode + 1))
                return {"ok": True}

            async def reset_path(self, contact):
                self.reset_calls += 1
                contact["out_path_len"] = -1
                contact["out_path"] = ""
                return {"ok": True}

            async def send_login_sync(self, contact, pwd, timeout=15):
                if self.fail_login:
                    return None
                return {"permissions": 1}

            async def req_status_sync(self, contact, timeout=15):
                return {"bat": 3910, "uptime": 600}

            async def req_telemetry_sync(self, contact, timeout=15):
                return [{"channel": 1, "type": "temperature", "value": 8.4}]

        async def run_test():
            # Direct mode forces 0-hop direct and NEVER falls back to reset_path even on login timeout.
            mc_direct_fail = PathTrackingMC(initial_len=2, initial_path="598be737", fail_login=True)
            em1, logs1 = [], []
            cmd_direct = bridge.parse_outbound_command(json.dumps({
                "cmd": "poll_repeater",
                "repeater_id": "furedi",
                "pubkey": "11447E5798DD9778",
                "password": "secret",
            }))
            self.assertEqual(cmd_direct["path_mode"], "direct")
            await poller.poll_repeater_async(mc_direct_fail, cmd_direct, set(), asyncio.Lock(), em1.append, logs1.append)
            self.assertEqual(mc_direct_fail.changed_calls, [("", 0)])
            self.assertEqual(mc_direct_fail.reset_calls, 0)
            self.assertFalse(em1[0]["ok"])
            self.assertEqual(em1[0]["route_mode"], "direct")
            self.assertFalse(any("secret" in msg for msg in logs1))

            # Custom mode applies 2-byte hop prefixes and mode=1.
            mc_custom = PathTrackingMC(initial_len=0, initial_path="", fail_login=False)
            em2 = []
            cmd_custom = bridge.parse_outbound_command(json.dumps({
                "cmd": "poll_repeater",
                "repeater_id": "furedi",
                "pubkey": "11447E5798DD9778",
                "password": "secret",
                "path_mode": "custom",
                "path": "598b, e737",
            }))
            await poller.poll_repeater_async(mc_custom, cmd_custom, set(), asyncio.Lock(), em2.append, lambda _: None)
            self.assertEqual(mc_custom.changed_calls, [("598be737", 1)])
            self.assertEqual(mc_custom.reset_calls, 0)
            self.assertTrue(em2[0]["ok"])
            self.assertEqual(em2[0]["route_mode"], "custom")
            self.assertEqual(em2[0]["route_path"], "598b,e737")

            # Flood mode sets reset_path when contact is direct.
            mc_flood = PathTrackingMC(initial_len=0, initial_path="", fail_login=False)
            em3 = []
            cmd_flood = {**cmd_direct, "path_mode": "flood"}
            await poller.poll_repeater_async(mc_flood, cmd_flood, set(), asyncio.Lock(), em3.append, lambda _: None)
            self.assertEqual(mc_flood.reset_calls, 1)
            self.assertEqual(em3[0]["route_mode"], "flood")

            # Radio mode leaves cached path untouched.
            mc_radio = PathTrackingMC(initial_len=2, initial_path="598be737", fail_login=False)
            em4 = []
            cmd_radio = {**cmd_direct, "path_mode": "radio"}
            await poller.poll_repeater_async(mc_radio, cmd_radio, set(), asyncio.Lock(), em4.append, lambda _: None)
            self.assertEqual(mc_radio.changed_calls, [])
            self.assertEqual(mc_radio.reset_calls, 0)
            self.assertEqual(em4[0]["route_mode"], "radio")
            self.assertEqual(em4[0]["route_path"], "598be737")

        asyncio.run(run_test())

    def test_repeater_acl_auth_mode_skips_password_and_falls_back_to_empty_login(self):
        import repeater_poller as poller

        class ACLMC:
            def __init__(self, need_empty_login=False):
                self.need_empty_login = need_empty_login
                self.login_pwds = []
                self.status_calls = 0
                self.commands = self

            def get_contact_by_key_prefix(self, prefix):
                return {"public_key": "11447e5798dd9778", "out_path_len": 0, "out_path": ""}

            async def send_login_sync(self, contact, pwd, timeout=15):
                self.login_pwds.append(pwd)
                return {"permissions": 3}

            async def req_status_sync(self, contact, timeout=15):
                self.status_calls += 1
                if self.need_empty_login and self.status_calls == 1:
                    return None
                return {"bat": 3850, "uptime": 900}

            async def req_telemetry_sync(self, contact, timeout=15):
                return [{"channel": 1, "type": "temperature", "value": 6.2}]

        async def run_test():
            cmd_acl = bridge.parse_outbound_command(json.dumps({
                "cmd": "poll_repeater",
                "repeater_id": "furedi",
                "pubkey": "11447E5798DD9778",
                "auth_mode": "acl",
                "password": "stale-password-ignored",
            }))
            self.assertEqual(cmd_acl["auth_mode"], "acl")
            self.assertEqual(cmd_acl["password"], "")

            # Direct ACL works without sending any login packet.
            mc1 = ACLMC(need_empty_login=False)
            em1 = []
            await poller.poll_repeater_async(mc1, cmd_acl, {"11447e5798dd9778"}, asyncio.Lock(), em1.append, lambda _: None)
            self.assertEqual(mc1.login_pwds, [])
            self.assertEqual(mc1.status_calls, 1)
            self.assertTrue(em1[0]["ok"])
            self.assertEqual(em1[0]["battery_mv"], 3850)

            # When first status returns None, falls back once to empty-password ACL login ("").
            mc2 = ACLMC(need_empty_login=True)
            em2 = []
            await poller.poll_repeater_async(mc2, cmd_acl, set(), asyncio.Lock(), em2.append, lambda _: None)
            self.assertEqual(mc2.login_pwds, [""])
            self.assertEqual(mc2.status_calls, 2)
            self.assertTrue(em2[0]["ok"])
            self.assertEqual(em2[0]["temp_c"], 6.2)

        asyncio.run(run_test())

if __name__ == "__main__":
    unittest.main()
