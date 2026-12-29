package geo

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/viktorcsati/meshcore-sentinel/internal/protocol"
)

const defaultNominatimURL = "https://nominatim.openstreetmap.org"

// NodeSummary describes a known mesh node and its resolved physical location.
type NodeSummary struct {
	PublicKey   string  `json:"public_key"`
	Prefix1     string  `json:"prefix1"`
	Prefix2     string  `json:"prefix2"`
	Name        string  `json:"name,omitempty"`
	NodeType    int     `json:"node_type,omitempty"`
	Lat         float64 `json:"lat,omitempty"`
	Lon         float64 `json:"lon,omitempty"`
	Town        string  `json:"town,omitempty"`
	Country     string  `json:"country,omitempty"`
	CountryCode string  `json:"country_code,omitempty"`
	DistanceKm  float64 `json:"distance_km,omitempty"`
	Source      string  `json:"source,omitempty"`
	UpdatedAt   string  `json:"updated_at,omitempty"`
}

type geoCacheEntry struct {
	Town        string `json:"town"`
	Country     string `json:"country"`
	CountryCode string `json:"country_code"`
	UpdatedAt   string `json:"updated_at"`
}

type geoLookupJob struct {
	Lat float64
	Lon float64
	Key string
}

// Atlas resolves MeshCore public keys, adverts, and hop hashes to physical Country + Nearest Town.
type Atlas struct {
	mu               sync.RWMutex
	nodesPath        string
	cachePath        string
	nodes            map[string]*NodeSummary
	cache            map[string]geoCacheEntry
	enableOnline     bool
	nominatimBaseURL string
	httpClient       *http.Client
	rateLimit        time.Duration
	jobs             chan geoLookupJob
	stopCh           chan struct{}
	closeOnce        sync.Once
	wg               sync.WaitGroup
}

// NewAtlas constructs a node location atlas backed by nodes.json and geo_cache.json in dataDir.
func NewAtlas(dataDir string, enableOnline bool) *Atlas {
	return NewAtlasWithOptions(dataDir, enableOnline, defaultNominatimURL, 1200*time.Millisecond, nil)
}

// NewAtlasWithOptions allows overriding Nominatim endpoint/rate-limit/client for deterministic tests.
func NewAtlasWithOptions(dataDir string, enableOnline bool, baseURL string, rateLimit time.Duration, client *http.Client) *Atlas {
	if client == nil {
		client = &http.Client{Timeout: 8 * time.Second}
	}
	if strings.TrimSpace(baseURL) == "" {
		baseURL = defaultNominatimURL
	}
	a := &Atlas{
		nodes:            make(map[string]*NodeSummary),
		cache:            make(map[string]geoCacheEntry),
		enableOnline:     enableOnline,
		nominatimBaseURL: strings.TrimRight(baseURL, "/"),
		httpClient:       client,
		rateLimit:        rateLimit,
		jobs:             make(chan geoLookupJob, 64),
		stopCh:           make(chan struct{}),
	}
	if strings.TrimSpace(dataDir) != "" {
		a.nodesPath = filepath.Join(dataDir, "nodes.json")
		a.cachePath = filepath.Join(dataDir, "geo_cache.json")
		a.loadState()
		if len(a.nodes) == 0 {
			a.seedFromDateFile(filepath.Join(dataDir, "events", time.Now().UTC().Format("2006-01-02")+".jsonl"))
		}
	}
	if a.enableOnline {
		a.wg.Add(1)
		go a.workerLoop()
	}
	return a
}

// Close stops background reverse geocoding cleanly.
func (a *Atlas) Close() {
	if a == nil {
		return
	}
	a.closeOnce.Do(func() {
		close(a.stopCh)
	})
	a.wg.Wait()
}

func coordCacheKey(lat, lon float64) string {
	return fmt.Sprintf("%.2f,%.2f", lat, lon)
}

func validCoords(lat, lon float64) bool {
	return lat >= -90 && lat <= 90 && lon >= -180 && lon <= 180 && (lat != 0 || lon != 0)
}

func (a *Atlas) loadState() {
	if raw, err := os.ReadFile(a.cachePath); err == nil {
		var c map[string]geoCacheEntry
		if json.Unmarshal(raw, &c) == nil && c != nil {
			a.cache = c
		}
	}
	if raw, err := os.ReadFile(a.nodesPath); err == nil {
		var list []*NodeSummary
		if json.Unmarshal(raw, &list) == nil {
			for _, n := range list {
				if n != nil && len(n.PublicKey) >= 4 {
					a.nodes[n.PublicKey] = n
				}
			}
		}
	}
}

func (a *Atlas) seedFromDateFile(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		var rec protocol.RecordedEvent
		if json.Unmarshal([]byte(sc.Text()), &rec) != nil {
			continue
		}
		if rec.Event.Type == protocol.EventRXLogData && rec.Event.PacketHex != "" {
			a.IngestRXLogHex(rec.Event.PacketHex)
		} else if rec.Event.Type == protocol.EventAdvert && rec.Event.BotPubKey != "" {
			a.UpsertNode(protocol.NodeInfo{
				PublicKey: rec.Event.BotPubKey,
				Name:      rec.Event.BotName,
				Lat:       rec.Event.Lat,
				Lon:       rec.Event.Lon,
				NodeType:  rec.Event.NodeType,
			})
		}
	}
}

func atomicSaveJSON(path string, v interface{}) {
	if path == "" {
		return
	}
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return
	}
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return
	}
	tmp := path + ".tmp"
	if os.WriteFile(tmp, append(data, '\n'), 0644) == nil {
		_ = os.Rename(tmp, path)
	}
}

func (a *Atlas) saveNodesLocked() {
	list := make([]*NodeSummary, 0, len(a.nodes))
	for _, n := range a.nodes {
		cp := *n
		list = append(list, &cp)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].PublicKey < list[j].PublicKey })
	atomicSaveJSON(a.nodesPath, list)
}

func (a *Atlas) applyLocationLocked(n *NodeSummary) (needOnline bool, job geoLookupJob) {
	if validCoords(n.Lat, n.Lon) {
		ck := coordCacheKey(n.Lat, n.Lon)
		if ce, ok := a.cache[ck]; ok && (ce.Town != "" || ce.Country != "") {
			n.Town = ce.Town
			n.Country = ce.Country
			n.CountryCode = ce.CountryCode
			n.DistanceKm = 0
			n.Source = "nominatim_cache"
			return false, geoLookupJob{}
		}
		town, country, cc, dist := NearestTown(n.Lat, n.Lon)
		n.Town = town
		n.Country = country
		n.CountryCode = cc
		n.DistanceKm = dist
		n.Source = "offline_gazetteer"
		return a.enableOnline, geoLookupJob{Lat: n.Lat, Lon: n.Lon, Key: ck}
	}
	if c, cc := CountryFromNameHint(n.Name); c != "" {
		n.Country = c
		n.CountryCode = cc
		if n.Source == "" {
			n.Source = "name_hint"
		}
	}
	return false, geoLookupJob{}
}

// UpsertNode merges node metadata, resolves its location immediately, and persists nodes.json.
func (a *Atlas) UpsertNode(info protocol.NodeInfo) {
	if a == nil {
		return
	}
	pub := strings.ToLower(strings.TrimSpace(info.PublicKey))
	if len(pub) < 4 {
		return
	}

	a.mu.Lock()
	existing, ok := a.nodes[pub]
	if !ok {
		existing = &NodeSummary{
			PublicKey: pub,
			Prefix1:   pub[:2],
			Prefix2:   pub[:4],
		}
		a.nodes[pub] = existing
	}
	if nm := strings.TrimSpace(info.Name); nm != "" {
		existing.Name = nm
	}
	if info.NodeType > 0 {
		existing.NodeType = info.NodeType
	}
	if validCoords(info.Lat, info.Lon) {
		existing.Lat = info.Lat
		existing.Lon = info.Lon
	}
	existing.UpdatedAt = time.Now().UTC().Format(time.RFC3339)

	needOnline, job := a.applyLocationLocked(existing)
	a.saveNodesLocked()
	a.mu.Unlock()

	if needOnline {
		select {
		case a.jobs <- job:
		default:
		}
	}
}

// IngestRXLogHex decodes any ADVERT frame embedded in packetHex and stores the node.
func (a *Atlas) IngestRXLogHex(packetHex string) bool {
	if a == nil || packetHex == "" {
		return false
	}
	node, ok := ParseAdvertPacketHex(packetHex)
	if !ok {
		return false
	}
	a.UpsertNode(node)
	return true
}

func (a *Atlas) bestNodeForPrefixLocked(prefix string) *NodeSummary {
	p := strings.ToLower(strings.TrimSpace(prefix))
	if len(p) < 2 {
		return nil
	}
	var best *NodeSummary
	bestScore := -1
	for _, n := range a.nodes {
		if !strings.HasPrefix(n.PublicKey, p) {
			continue
		}
		score := 0
		if n.NodeType == 2 {
			score += 100 // Repeater
		}
		if validCoords(n.Lat, n.Lon) {
			score += 50
		}
		if n.Town != "" || n.Country != "" {
			score += 20
		}
		if n.Name != "" {
			score += 10
		}
		if best == nil || score > bestScore || (score == bestScore && n.UpdatedAt > best.UpdatedAt) {
			best = n
			bestScore = score
		}
	}
	return best
}

func (a *Atlas) findSenderNodeLocked(sender, senderPubKey string) *NodeSummary {
	if pk := strings.ToLower(strings.TrimSpace(senderPubKey)); len(pk) >= 4 {
		if n, ok := a.nodes[pk]; ok {
			return n
		}
		if n := a.bestNodeForPrefixLocked(pk); n != nil {
			return n
		}
	}
	s := strings.TrimSpace(sender)
	if s == "" {
		return nil
	}
	var best *NodeSummary
	for _, n := range a.nodes {
		if strings.EqualFold(strings.TrimSpace(n.Name), s) {
			if best == nil || validCoords(n.Lat, n.Lon) {
				best = n
			}
		}
	}
	return best
}

// ResolvePath resolves every path hash to a known node/location and determines origin location.
func (a *Atlas) ResolvePath(sender, senderPubKey string, pathHashes []string) (*protocol.HopLocation, []protocol.HopLocation) {
	if a == nil {
		return nil, nil
	}
	a.mu.RLock()
	defer a.mu.RUnlock()

	var pathLocs []protocol.HopLocation
	for _, h := range pathHashes {
		cleanH := strings.ToLower(strings.TrimSpace(h))
		if cleanH == "" {
			continue
		}
		hl := protocol.HopLocation{Hash: cleanH, Source: "unknown"}
		if n := a.bestNodeForPrefixLocked(cleanH); n != nil {
			hl.NodeName = n.Name
			hl.Town = n.Town
			hl.Country = n.Country
			hl.CountryCode = n.CountryCode
			hl.Lat = n.Lat
			hl.Lon = n.Lon
			hl.DistanceKm = n.DistanceKm
			hl.Source = n.Source
			if hl.Source == "" {
				hl.Source = "node"
			}
		}
		pathLocs = append(pathLocs, hl)
	}

	// Origin resolution priority: sender GPS/advert -> first resolved path hop -> name hint.
	if sn := a.findSenderNodeLocked(sender, senderPubKey); sn != nil && (sn.Town != "" || sn.Country != "") {
		return &protocol.HopLocation{
			NodeName:    sn.Name,
			Town:        sn.Town,
			Country:     sn.Country,
			CountryCode: sn.CountryCode,
			Lat:         sn.Lat,
			Lon:         sn.Lon,
			DistanceKm:  sn.DistanceKm,
			Source:      "sender_" + sn.Source,
		}, pathLocs
	}

	for _, hop := range pathLocs {
		if hop.Town != "" || hop.Country != "" {
			origin := hop
			origin.Source = "first_hop"
			return &origin, pathLocs
		}
	}

	if c, cc := CountryFromNameHint(sender); c != "" {
		return &protocol.HopLocation{
			NodeName:    sender,
			Country:     c,
			CountryCode: cc,
			Source:      "name_hint",
		}, pathLocs
	}

	return nil, pathLocs
}

// SnapshotNodes returns all known mesh nodes sorted by name/pubkey.
func (a *Atlas) SnapshotNodes() []NodeSummary {
	if a == nil {
		return nil
	}
	a.mu.RLock()
	out := make([]NodeSummary, 0, len(a.nodes))
	for _, n := range a.nodes {
		out = append(out, *n)
	}
	a.mu.RUnlock()
	sort.Slice(out, func(i, j int) bool {
		if out[i].Name != out[j].Name {
			if out[i].Name == "" {
				return false
			}
			if out[j].Name == "" {
				return true
			}
			return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
		}
		return out[i].PublicKey < out[j].PublicKey
	})
	return out
}

func (a *Atlas) workerLoop() {
	defer a.wg.Done()
	for {
		select {
		case <-a.stopCh:
			return
		case job := <-a.jobs:
			a.mu.RLock()
			_, cached := a.cache[job.Key]
			a.mu.RUnlock()
			if cached {
				continue
			}

			town, country, cc, ok := a.fetchNominatim(job.Lat, job.Lon)
			if ok && (town != "" || country != "") {
				a.mu.Lock()
				a.cache[job.Key] = geoCacheEntry{
					Town:        town,
					Country:     country,
					CountryCode: cc,
					UpdatedAt:   time.Now().UTC().Format(time.RFC3339),
				}
				atomicSaveJSON(a.cachePath, a.cache)
				for _, n := range a.nodes {
					if validCoords(n.Lat, n.Lon) && coordCacheKey(n.Lat, n.Lon) == job.Key {
						n.Town = town
						n.Country = country
						n.CountryCode = cc
						n.DistanceKm = 0
						n.Source = "nominatim"
					}
				}
				a.saveNodesLocked()
				a.mu.Unlock()
			}

			if a.rateLimit > 0 {
				timer := time.NewTimer(a.rateLimit)
				select {
				case <-a.stopCh:
					timer.Stop()
					return
				case <-timer.C:
				}
			}
		}
	}
}

func (a *Atlas) fetchNominatim(lat, lon float64) (town, country, cc string, ok bool) {
	url := fmt.Sprintf("%s/reverse?format=jsonv2&lat=%.5f&lon=%.5f&zoom=10&accept-language=en", a.nominatimBaseURL, lat, lon)
	ctx, cancel := context.WithTimeout(context.Background(), 7*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", "", "", false
	}
	req.Header.Set("User-Agent", "meshcore-sentinel/0.1 (lora-mesh-monitor)")

	resp, err := a.httpClient.Do(req)
	if err != nil {
		return "", "", "", false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", "", "", false
	}

	var body struct {
		Address map[string]string `json:"address"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return "", "", "", false
	}
	addr := body.Address
	for _, k := range []string{"city", "town", "village", "municipality", "borough", "suburb", "county"} {
		if v := strings.TrimSpace(addr[k]); v != "" {
			town = v
			break
		}
	}
	country = strings.TrimSpace(addr["country"])
	cc = strings.ToUpper(strings.TrimSpace(addr["country_code"]))
	return town, country, cc, (town != "" || country != "")
}
