import json
import unittest

import meshcore_bridge as bridge


class TestMeshcoreBridge(unittest.TestCase):
    def test_normalize_channel_msg_splits_sender_and_2b_path(self):
        ev = bridge.normalize_channel_msg({
            "channel_idx": 1,
            "text": "Vook: ping",
            "path_len": 2,
            "path": bytes.fromhex("a1b2c3d4"),
            "SNR": 5.5,
            "rssi": -102,
        }, {1: "#ping"})
        self.assertEqual(ev["type"], "channel_msg")
        self.assertEqual(ev["channel_name"], "#ping")
        self.assertEqual(ev["sender"], "Vook")
        self.assertEqual(ev["text"], "ping")
        self.assertEqual(ev["path_hashes"], ["a1b2", "c3d4"])
        self.assertEqual(ev["snr"], 5.5)
        self.assertEqual(ev["rssi"], -102)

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


if __name__ == "__main__":
    unittest.main()
