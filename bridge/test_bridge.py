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

if __name__ == "__main__":
    unittest.main()
