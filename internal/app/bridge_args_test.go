package app

import (
	"reflect"
	"testing"

	"github.com/viktorcsati/meshcore-sentinel/internal/config"
)

func TestBuildBridgeArgs(t *testing.T) {
	cases := []struct {
		name string
		cfg  config.BridgeConfig
		want []string
	}{
		{
			name: "serial with baud",
			cfg: config.BridgeConfig{
				Script:     "bridge/meshcore_bridge.py",
				Mode:       "serial",
				SerialPort: "/dev/meshcore-serial/meshcore",
				BaudRate:   115200,
			},
			want: []string{"bridge/meshcore_bridge.py", "--serial", "/dev/meshcore-serial/meshcore", "--baud", "115200"},
		},
		{
			name: "serial without baud",
			cfg: config.BridgeConfig{
				Script:     "bridge/meshcore_bridge.py",
				Mode:       "serial",
				SerialPort: "/dev/ttyUSB0",
			},
			want: []string{"bridge/meshcore_bridge.py", "--serial", "/dev/ttyUSB0"},
		},
		{
			name: "ble mode",
			cfg: config.BridgeConfig{
				Script:     "bridge/meshcore_bridge.py",
				Mode:       "ble",
				BLEAddress: "AA:BB:CC:DD:EE:FF",
			},
			want: []string{"bridge/meshcore_bridge.py", "--ble", "AA:BB:CC:DD:EE:FF"},
		},
		{
			name: "tcp mode",
			cfg: config.BridgeConfig{
				Script:     "bridge/meshcore_bridge.py",
				Mode:       "tcp",
				TCPAddress: "127.0.0.1:4403",
			},
			want: []string{"bridge/meshcore_bridge.py", "--tcp", "127.0.0.1:4403"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := buildBridgeArgs(tc.cfg)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("buildBridgeArgs() = %v, want %v", got, tc.want)
			}
		})
	}
}
