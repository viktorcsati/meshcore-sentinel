package geo

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/viktorcsati/meshcore-sentinel/internal/protocol"
)

func TestParseAdvertPacketHexRealCapturedPackets(t *testing.T) {
	cases := []struct {
		name      string
		hex       string
		wantName  string
		wantType  int
		wantKey   string
		wantLat   float64
		wantLon   float64
		wantTown  string
		wantCC    string
	}{
		{
			name:     "Grand Hotel Savoy (1B route, Budapest HU)",
			hex:      "1102b6e7810de991e359363b9b7130ee48804dbd8bd9ee067fd48c41fe6087d9e6ededada7d4a8668b972e1e889fd807c42f9083c1f89066224d542ab44ab7a2b3accb4daec02182b8581e11e31c87d4541fce49286dd34bb4b6adb2f7437704353548e0ffc62b049216b7d402e80123014772616e6420486f74656c205361766f79",
			wantName: "Grand Hotel Savoy",
			wantType: 2,
			wantKey:  "810de991",
			wantLat:  47.494934,
			wantLon:  19.071464,
			wantTown: "Budapest",
			wantCC:   "HU",
		},
		{
			name:     "SK-BA-Vrakuna (1B route, Bratislava SK)",
			hex:      "1105bbd6d92659c43348f9396b241f2042bb81c9c57a3ac2701b3de275f6535be8e803da6262ace8f8d0660e49f7b341bcf9c1d299b4701813b6ad2d01f6f60a1d6b0b87eb03d5a8266d8212a610b8abba521b2394b57397a7465ff4779eb06e6c01f3911d7a416b44060492b6bfde0203940601534b2d42412d5672616b756e61",
			wantName: "SK-BA-Vrakuna",
			wantType: 2,
			wantKey:  "c43348f9",
			wantLat:  48.152502,
			wantLon:  17.208323,
			wantTown: "Bratislava",
			wantCC:   "SK",
		},
		{
			name:     "SK-PU-3 (2B route, Puchov SK)",
			hex:      "11456c27d601d9139f97598bde9f73f13e808d4916b4682954c062c5bb07f50e30d4b33eba078080d17c73b1c68a336babebdb1c4c4862ffd02441d9ad9a703e15b6d3204e6ca5d3f86eb71e99c8de63e8553fe7364188531511cc6e004bdbe278d35a5f10a1e28b0c9e4f1430c42e00929ca5ee02c6211601534b2d50552d33",
			wantName: "SK-PU-3",
			wantType: 2,
			wantKey:  "de9f73f1",
			wantLat:  49.194396,
			wantLon:  18.227654,
			wantTown: "Puchov",
			wantCC:   "SK",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			node, ok := ParseAdvertPacketHex(tc.hex)
			if !ok {
				t.Fatalf("ParseAdvertPacketHex failed")
			}
			if node.Name != tc.wantName || node.NodeType != tc.wantType || node.PublicKey[:8] != tc.wantKey {
				t.Fatalf("got %+v", node)
			}
			town, _, cc, _ := NearestTown(node.Lat, node.Lon)
			if town != tc.wantTown || cc != tc.wantCC {
				t.Fatalf("NearestTown=(%s, %s), want (%s, %s)", town, cc, tc.wantTown, tc.wantCC)
			}
		})
	}
}

func TestCountryFromNameHint(t *testing.T) {
	if c, cc := CountryFromNameHint("Milan-OM5ABO"); c != "Slovakia" || cc != "SK" {
		t.Fatalf("expected Slovakia SK for OM5ABO, got %s %s", c, cc)
	}
	if c, cc := CountryFromNameHint("HU-BU3-Pisti"); c != "Hungary" || cc != "HU" {
		t.Fatalf("expected Hungary HU, got %s %s", c, cc)
	}
	if c, cc := CountryFromNameHint("Folyamigeb-HU"); c != "Hungary" || cc != "HU" {
		t.Fatalf("expected Hungary HU suffix, got %s %s", c, cc)
	}
}

func TestAtlasResolvePath1B2BAndNominatimCache(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lat := r.URL.Query().Get("lat")
		if strings.HasPrefix(lat, "48.") {
			json.NewEncoder(w).Encode(map[string]interface{}{
				"address": map[string]string{
					"town":         "Kremnica",
					"country":      "Slovakia",
					"country_code": "sk",
				},
			})
			return
		}
		json.NewEncoder(w).Encode(map[string]interface{}{
			"address": map[string]string{
				"city":         "Budapest",
				"country":      "Hungary",
				"country_code": "hu",
			},
		})
	}))
	defer ts.Close()

	dataDir := t.TempDir()
	atlas := NewAtlasWithOptions(dataDir, true, ts.URL, 0, ts.Client())
	defer atlas.Close()

	// Insert repeater (2B hash 'de9f') and another node ('810d')
	atlas.UpsertNode(protocol.NodeInfo{
		PublicKey: "de9f73f1aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		Name:      "SK-PU-3",
		Lat:       48.7057,
		Lon:       18.9051,
		NodeType:  2,
	})
	atlas.UpsertNode(protocol.NodeInfo{
		PublicKey: "810de991bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
		Name:      "Grand Hotel Savoy",
		Lat:       47.4949,
		Lon:       19.0715,
		NodeType:  2,
	})

	// Wait briefly for mock Nominatim lookup to cache & refine both entries.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		nodes := atlas.SnapshotNodes()
		if len(nodes) == 2 && nodes[0].Source == "nominatim" && nodes[1].Source == "nominatim" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	// Test resolving mixed 2-byte and 1-byte prefixes in a path: ["de9f", "81"]
	origin, hops := atlas.ResolvePath("UnknownSender", "", []string{"de9f", "81"})
	if len(hops) != 2 {
		t.Fatalf("expected 2 resolved hops, got %d", len(hops))
	}
	if hops[0].Town != "Kremnica" || hops[0].CountryCode != "SK" {
		t.Fatalf("expected hop 0 Kremnica SK, got %+v", hops[0])
	}
	if hops[1].Town != "Budapest" || hops[1].CountryCode != "HU" {
		t.Fatalf("expected hop 1 Budapest HU, got %+v", hops[1])
	}
	if origin == nil || origin.Town != "Kremnica" || origin.Source != "first_hop" {
		t.Fatalf("expected origin Kremnica via first_hop, got %+v", origin)
	}

	// Restart Atlas sharing same dataDir and verify persisted nodes & geo_cache load offline.
	atlas.Close()
	atlas2 := NewAtlasWithOptions(dataDir, false, "", 0, nil)
	defer atlas2.Close()
	if got := atlas2.SnapshotNodes(); len(got) != 2 {
		t.Fatalf("expected 2 persisted nodes in %s, got %d", filepath.Join(dataDir, "nodes.json"), len(got))
	}
}
