package protocol

import (
	"encoding/json"
	"strings"
	"time"
)

const (
	// SchemaVersion marks the portable NDJSON record schema version.
	SchemaVersion = 1

	EventChannelMsg        = "channel_msg"
	EventRXLogData         = "rx_log_data"
	EventAdvert            = "advert"
	EventSelfInfo          = "self_info"
	EventStatus            = "status"
	EventNodesSync         = "nodes_sync"
	EventRepeaterTelemetry = "repeater_telemetry"

	CmdSendChannelMsg = "send_channel_msg"
	CmdPollRepeater   = "poll_repeater"

	DecisionReplied            = "replied"
	DecisionDryRun             = "dry_run"
	DecisionSuppressedCooldown = "suppressed_cooldown"
	DecisionSuppressedLoop     = "suppressed_loop"
	DecisionIgnored            = "ignored"
)

// ChannelInfo represents a configured channel slot discovered on the radio.
type ChannelInfo struct {
	Idx  int    `json:"idx"`
	Name string `json:"name"`
}

// NodeInfo describes a discovered MeshCore node/repeater from contacts or adverts.
type NodeInfo struct {
	PublicKey string  `json:"public_key"`
	Name      string  `json:"name,omitempty"`
	Lat       float64 `json:"lat,omitempty"`
	Lon       float64 `json:"lon,omitempty"`
	NodeType  int     `json:"node_type,omitempty"`
}

// HopLocation holds resolved physical location metadata for a message origin or path hop.
type HopLocation struct {
	Hash        string  `json:"hash,omitempty"`
	NodeName    string  `json:"node_name,omitempty"`
	Town        string  `json:"town,omitempty"`
	Country     string  `json:"country,omitempty"`
	CountryCode string  `json:"country_code,omitempty"`
	Lat         float64 `json:"lat,omitempty"`
	Lon         float64 `json:"lon,omitempty"`
	DistanceKm  float64 `json:"distance_km,omitempty"`
	Source      string  `json:"source,omitempty"`
}

// InboundEvent is one normalized NDJSON event emitted by meshcore_bridge.py.
type InboundEvent struct {
	Type            string        `json:"type"`
	Timestamp       string        `json:"ts"`
	SenderTimestamp int64         `json:"sender_timestamp,omitempty"`
	ChannelIdx      int           `json:"channel_idx,omitempty"`
	ChannelName     string        `json:"channel_name,omitempty"`
	Sender          string        `json:"sender,omitempty"`
	SenderPubKey    string        `json:"sender_pubkey,omitempty"`
	Text            string        `json:"text,omitempty"`
	PathLen         int           `json:"path_len,omitempty"`
	PathHashes      []string      `json:"path_hashes,omitempty"`
	SNR             float64       `json:"snr,omitempty"`
	RSSI            int           `json:"rssi,omitempty"`
	PacketHex       string        `json:"packet_hex,omitempty"`
	PacketHash      string        `json:"packet_hash,omitempty"`
	BotName         string        `json:"bot_name,omitempty"`
	BotPubKey       string        `json:"bot_pubkey,omitempty"`
	Lat             float64       `json:"lat,omitempty"`
	Lon             float64       `json:"lon,omitempty"`
	NodeType        int           `json:"node_type,omitempty"`
	Channels        []ChannelInfo `json:"channels,omitempty"`
	Nodes           []NodeInfo    `json:"nodes,omitempty"`
	Status          string        `json:"status,omitempty"`
	RepeaterID      string        `json:"repeater_id,omitempty"`
	PubKey          string        `json:"pubkey,omitempty"`
	RequestID       string        `json:"request_id,omitempty"`
	OK              *bool         `json:"ok,omitempty"`
	Error           string        `json:"error,omitempty"`
	BatteryMV       int           `json:"battery_mv,omitempty"`
	VoltageV        float64       `json:"voltage_v,omitempty"`
	TempC           *float64      `json:"temp_c,omitempty"`
	HumidityPct     *float64      `json:"humidity_pct,omitempty"`
	PressureHPa     *float64      `json:"pressure_hpa,omitempty"`
	UptimeSec       uint32        `json:"uptime_sec,omitempty"`
	NoiseFloor      int           `json:"noise_floor,omitempty"`
	LastRSSI        int           `json:"last_rssi,omitempty"`
	LastSNR         float64       `json:"last_snr,omitempty"`
	TxQueueLen      int           `json:"tx_queue_len,omitempty"`
	NbRecv          uint32        `json:"nb_recv,omitempty"`
	NbSent          uint32        `json:"nb_sent,omitempty"`
	AirtimeSec      uint32        `json:"airtime_sec,omitempty"`
	RxAirtimeSec    uint32        `json:"rx_airtime_sec,omitempty"`
	RouteMode       string        `json:"route_mode,omitempty"`
	RoutePath       string        `json:"route_path,omitempty"`
}

// OutboundCommand is one NDJSON command written to meshcore_bridge.py stdin.
type OutboundCommand struct {
	Cmd        string `json:"cmd"`
	ChannelIdx int    `json:"channel_idx"`
	Text       string `json:"text,omitempty"`
	RepeaterID string `json:"repeater_id,omitempty"`
	PubKey     string `json:"pubkey,omitempty"`
	AuthMode   string `json:"auth_mode,omitempty"`
	Password   string `json:"password,omitempty"`
	PathMode   string `json:"path_mode,omitempty"`
	Path       string `json:"path,omitempty"`
	RequestID  string `json:"request_id,omitempty"`
}

// RecordedEvent is the portable NDJSON row written to data/events/YYYY-MM-DD.jsonl.
type RecordedEvent struct {
	SchemaVersion  int           `json:"schema_version"`
	RecordedAt     string        `json:"recorded_at"`
	Event          InboundEvent  `json:"event"`
	Hops           int           `json:"hops,omitempty"`
	PathHashes     []string      `json:"path_hashes,omitempty"`
	SNR            float64       `json:"snr,omitempty"`
	RSSI           int           `json:"rssi,omitempty"`
	OriginLocation *HopLocation  `json:"origin_location,omitempty"`
	PathLocations  []HopLocation `json:"path_locations,omitempty"`
	Decision       string        `json:"decision,omitempty"`
	ReplyText      string        `json:"reply_text,omitempty"`
	SuppressReason string        `json:"suppress_reason,omitempty"`
}

// DecodeInbound parses one NDJSON line into an InboundEvent.
func DecodeInbound(line []byte) (InboundEvent, error) {
	var ev InboundEvent
	err := json.Unmarshal(line, &ev)
	if ev.Timestamp == "" {
		ev.Timestamp = time.Now().UTC().Format(time.RFC3339)
	}
	return ev, err
}

// EncodeCommand serializes an OutboundCommand as compact single-line JSON.
func EncodeCommand(cmd OutboundCommand) ([]byte, error) {
	return json.Marshal(cmd)
}

// SanitizeASCII keeps printable 7-bit ASCII (0x20..0x7E), collapses whitespace,
// and truncates to at most maxLen bytes. Zero emojis or multi-byte characters remain.
func SanitizeASCII(s string, maxLen int) string {
	var b strings.Builder
	b.Grow(len(s))
	lastSpace := false
	for i := 0; i < len(s); i++ {
		ch := s[i]
		// Handle whitespace characters (tab, newline, carriage return) BEFORE the ASCII guard.
		if ch == '\t' || ch == '\n' || ch == '\r' {
			if b.Len() > 0 && !lastSpace {
				b.WriteByte(' ')
				lastSpace = true
			}
			continue
		}
		if ch >= 0x20 && ch <= 0x7e {
			if ch == ' ' {
				if b.Len() > 0 && !lastSpace {
					b.WriteByte(' ')
					lastSpace = true
				}
				continue
			}
			b.WriteByte(ch)
			lastSpace = false
		}
	}
	out := strings.TrimSpace(b.String())
	if maxLen > 0 && len(out) > maxLen {
		out = strings.TrimSpace(out[:maxLen])
	}
	return out
}
