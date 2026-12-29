package geo

import (
	"encoding/binary"
	"encoding/hex"
	"math"
	"strings"
	"unicode/utf8"

	"github.com/viktorcsati/meshcore-sentinel/internal/protocol"
)

// ParseAdvertPacketHex decodes a binary MeshCore ADVERT packet (ptype == 4) from raw packet hex.
func ParseAdvertPacketHex(packetHex string) (protocol.NodeInfo, bool) {
	cleaned := strings.TrimSpace(packetHex)
	if len(cleaned) < 210 {
		return protocol.NodeInfo{}, false
	}
	raw, err := hex.DecodeString(cleaned)
	if err != nil || len(raw) < 103 {
		return protocol.NodeInfo{}, false
	}

	hdr := raw[0]
	route := hdr & 0x03
	ptype := (hdr >> 2) & 0x0F
	if ptype != 4 {
		return protocol.NodeInfo{}, false
	}

	off := 1
	if route == 0 || route == 3 {
		off += 4 // 4-byte transport codes
	}
	if off >= len(raw) {
		return protocol.NodeInfo{}, false
	}
	plenByte := raw[off]
	off++
	hashSize := int((plenByte>>6)&0x03) + 1
	hopCount := int(plenByte & 0x3F)
	off += hopCount * hashSize
	if off+101 > len(raw) {
		return protocol.NodeInfo{}, false
	}

	pay := raw[off:]
	pubkey := strings.ToLower(hex.EncodeToString(pay[:32]))
	flags := pay[100]
	nodeType := int(flags & 0x0F)
	po := 101

	var lat, lon float64
	if flags&0x10 != 0 {
		if po+8 > len(pay) {
			return protocol.NodeInfo{}, false
		}
		latRaw := int32(binary.LittleEndian.Uint32(pay[po : po+4]))
		lonRaw := int32(binary.LittleEndian.Uint32(pay[po+4 : po+8]))
		latCand := float64(latRaw) / 1e6
		lonCand := float64(lonRaw) / 1e6
		if !math.IsNaN(latCand) && !math.IsNaN(lonCand) &&
			latCand >= -90.0 && latCand <= 90.0 && lonCand >= -180.0 && lonCand <= 180.0 &&
			(latCand != 0 || lonCand != 0) {
			lat = latCand
			lon = lonCand
		}
		po += 8
	}
	if flags&0x20 != 0 {
		po += 2
	}
	if flags&0x40 != 0 {
		po += 2
	}
	var name string
	if flags&0x80 != 0 && po < len(pay) {
		rawName := strings.TrimRight(string(pay[po:]), "\x00")
		if utf8.ValidString(rawName) {
			name = strings.TrimSpace(rawName)
		}
	}

	return protocol.NodeInfo{
		PublicKey: pubkey,
		Name:      name,
		Lat:       lat,
		Lon:       lon,
		NodeType:  nodeType,
	}, true
}
