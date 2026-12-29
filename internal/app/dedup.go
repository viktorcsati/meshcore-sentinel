package app

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/viktorcsati/meshcore-sentinel/internal/protocol"
)

const defaultDedupCapacity = 500

type messageDeduper struct {
	mu       sync.Mutex
	filePath string
	cap      int
	order    []string
	seen     map[string]struct{}
}

func exactMsgKey(ev protocol.InboundEvent) string {
	if ev.SenderTimestamp <= 0 {
		return ""
	}
	return fmt.Sprintf("ts:%d|%d|%s|%s",
		ev.SenderTimestamp,
		ev.ChannelIdx,
		strings.TrimSpace(ev.Sender),
		strings.TrimSpace(ev.Text),
	)
}

func rfMsgKey(ev protocol.InboundEvent) string {
	return fmt.Sprintf("rf:%s|%s|%s|%d|%.1f",
		strings.ToLower(strings.TrimSpace(ev.ChannelName)),
		strings.TrimSpace(ev.Sender),
		strings.TrimSpace(ev.Text),
		ev.PathLen,
		ev.SNR,
	)
}

func newMessageDeduper(dataDir string) *messageDeduper {
	d := &messageDeduper{
		cap:  defaultDedupCapacity,
		seen: make(map[string]struct{}, defaultDedupCapacity),
	}
	if strings.TrimSpace(dataDir) == "" {
		return d
	}
	d.filePath = filepath.Join(dataDir, "seen_messages.json")
	d.loadSaved()
	d.seedFromDateFile(filepath.Join(dataDir, "events", time.Now().UTC().Format("2006-01-02")+".jsonl"))
	return d
}

func (d *messageDeduper) addKeyLocked(k string) bool {
	if k == "" {
		return false
	}
	if _, exists := d.seen[k]; exists {
		return false
	}
	d.seen[k] = struct{}{}
	d.order = append(d.order, k)
	for len(d.order) > d.cap {
		oldest := d.order[0]
		d.order = d.order[1:]
		delete(d.seen, oldest)
	}
	return true
}

func (d *messageDeduper) loadSaved() {
	data, err := os.ReadFile(d.filePath)
	if err != nil {
		return
	}
	var keys []string
	if err := json.Unmarshal(data, &keys); err != nil {
		return
	}
	for _, k := range keys {
		d.addKeyLocked(k)
	}
}

func (d *messageDeduper) seedFromDateFile(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var rec protocol.RecordedEvent
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			continue
		}
		if rec.Event.Type != protocol.EventChannelMsg {
			continue
		}
		if ek := exactMsgKey(rec.Event); ek != "" {
			d.addKeyLocked(ek)
		}
		d.addKeyLocked(rfMsgKey(rec.Event))
	}
}

func (d *messageDeduper) saveLocked() {
	if d.filePath == "" {
		return
	}
	if err := os.MkdirAll(filepath.Dir(d.filePath), 0755); err != nil {
		return
	}
	data, err := json.Marshal(d.order)
	if err != nil {
		return
	}
	tmp := d.filePath + ".tmp"
	if err := os.WriteFile(tmp, data, 0644); err != nil {
		return
	}
	_ = os.Rename(tmp, d.filePath)
}

// SeenOrMark reports whether ev is a replayed backlog/duplicate message and records newly seen keys.
func (d *messageDeduper) SeenOrMark(ev protocol.InboundEvent, withinConnectSync bool) bool {
	d.mu.Lock()
	defer d.mu.Unlock()

	ek := exactMsgKey(ev)
	rk := rfMsgKey(ev)

	if ek != "" {
		if _, ok := d.seen[ek]; ok {
			return true
		}
		if withinConnectSync {
			if _, ok := d.seen[rk]; ok {
				if d.addKeyLocked(ek) {
					d.saveLocked()
				}
				return true
			}
		}
		changed := d.addKeyLocked(ek)
		if d.addKeyLocked(rk) {
			changed = true
		}
		if changed {
			d.saveLocked()
		}
		return false
	}

	if withinConnectSync {
		if _, ok := d.seen[rk]; ok {
			return true
		}
	}
	if d.addKeyLocked(rk) {
		d.saveLocked()
	}
	return false
}
