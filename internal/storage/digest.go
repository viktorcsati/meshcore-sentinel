package storage

import (
	"bufio"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"time"

	"github.com/viktorcsati/meshcore-sentinel/internal/config"
	"github.com/viktorcsati/meshcore-sentinel/internal/protocol"
)

// DigestOutput holds the structured summary of a day's events.
type DigestOutput struct {
	Date              string         `json:"date"`
	HourlyCounts      map[string]int `json:"hourly_counts"`
	EventTotals       map[string]int `json:"event_totals"`
	DecisionTotals    map[string]int `json:"decision_totals"`
	SNRStats          Stats          `json:"snr_stats"`
	RSSIStats         Stats          `json:"rssi_stats"`
	HopHistogram      map[int]int    `json:"hop_histogram"`
	TopRepeaterHashes []string       `json:"top_repeater_hashes"`
	TopSenders        []string       `json:"top_senders"`
}

// Stats holds min, avg, max for a numeric metric.
type Stats struct {
	Min float64 `json:"min"`
	Avg float64 `json:"avg"`
	Max float64 `json:"max"`
}

// DigestAccumulator collects running statistics from events.
type DigestAccumulator struct {
	hourlyCounts     map[string]int
	eventTotals      map[string]int
	decisionTotals   map[string]int
	snrMin, snrMax   float64
	snrSum           float64
	snrCount         int
	rssiMin, rssiMax int
	rssiSum          int
	rssiCount        int
	hopHistogram     map[int]int
	repeaterCounts   map[string]int
	senderCounts     map[string]int
}

// NewDigestAccumulator returns a zero-valued accumulator.
func NewDigestAccumulator() *DigestAccumulator {
	return &DigestAccumulator{
		hourlyCounts:   make(map[string]int),
		eventTotals:    make(map[string]int),
		decisionTotals: make(map[string]int),
		snrMin:         math.MaxFloat64,
		rssiMin:        math.MaxInt32,
		hopHistogram:   make(map[int]int),
		repeaterCounts: make(map[string]int),
		senderCounts:   make(map[string]int),
	}
}

// AddEvent updates all running stats from a single event.
func (a *DigestAccumulator) AddEvent(ev protocol.RecordedEvent) {
	// Parse hour from RecordedAt
	t, err := time.Parse(time.RFC3339, ev.RecordedAt)
	hourKey := ""
	if err == nil {
		hourKey = t.Format("15") // "HH" format
	}

	if hourKey != "" {
		a.hourlyCounts[hourKey]++
	}

	eventType := ev.Event.Type
	if eventType != "" {
		a.eventTotals[eventType]++
	}

	if ev.Decision != "" {
		a.decisionTotals[ev.Decision]++
	}

	// SNR stats
	snr := ev.SNR
	if a.snrCount == 0 {
		a.snrMin = snr
		a.snrMax = snr
	} else {
		if snr < a.snrMin {
			a.snrMin = snr
		}
		if snr > a.snrMax {
			a.snrMax = snr
		}
	}
	a.snrSum += snr
	a.snrCount++

	// RSSI stats
	rssi := ev.RSSI
	if a.rssiCount == 0 {
		a.rssiMin = rssi
		a.rssiMax = rssi
	} else {
		if rssi < a.rssiMin {
			a.rssiMin = rssi
		}
		if rssi > a.rssiMax {
			a.rssiMax = rssi
		}
	}
	a.rssiSum += rssi
	a.rssiCount++

	// Hop histogram
	hops := ev.Hops
	a.hopHistogram[hops]++

	// Repeater hashes (path hashes)
	for _, hash := range ev.PathHashes {
		if hash != "" {
			a.repeaterCounts[hash]++
		}
	}

	// Sender counts
	sender := ev.Event.Sender
	if sender != "" {
		a.senderCounts[sender]++
	}
}

// Summary computes averages and returns the final struct.
func (a *DigestAccumulator) Summary(date string, topN int) DigestOutput {
	var snrStats Stats
	if a.snrCount > 0 {
		snrStats = Stats{
			Min: a.snrMin,
			Avg: a.snrSum / float64(a.snrCount),
			Max: a.snrMax,
		}
	}

	var rssiStats Stats
	if a.rssiCount > 0 {
		rssiStats = Stats{
			Min: float64(a.rssiMin),
			Avg: float64(a.rssiSum) / float64(a.rssiCount),
			Max: float64(a.rssiMax),
		}
	}

	return DigestOutput{
		Date:              date,
		HourlyCounts:      a.hourlyCounts,
		EventTotals:       a.eventTotals,
		DecisionTotals:    a.decisionTotals,
		SNRStats:          snrStats,
		RSSIStats:         rssiStats,
		HopHistogram:      a.hopHistogram,
		TopRepeaterHashes: topNFromMap(a.repeaterCounts, topN),
		TopSenders:        topNFromMap(a.senderCounts, topN),
	}
}

// DigestGenerator reads daily .jsonl files and produces summary JSON.
type DigestGenerator struct {
	dataDir      string
	summariesDir string
}

// NewDigestGenerator creates a new DigestGenerator from configuration.
func NewDigestGenerator(cfg config.StorageConfig) *DigestGenerator {
	return &DigestGenerator{
		dataDir:      cfg.DataDir,
		summariesDir: filepath.Join(cfg.DataDir, "summaries"),
	}
}

// Generate reads <dataDir>/<date>.jsonl, feeds events to accumulator, writes JSON to <summariesDir>/<date>.summary.json.
func (g *DigestGenerator) Generate(date string, topN int) error {
	inputPath := filepath.Join(g.dataDir, date+".jsonl")
	outputPath := filepath.Join(g.summariesDir, date+".summary.json")

	// Ensure summaries directory exists
	if err := os.MkdirAll(g.summariesDir, 0755); err != nil {
		return fmt.Errorf("create summaries dir: %w", err)
	}

	f, err := os.Open(inputPath)
	if err != nil {
		if os.IsNotExist(err) {
			// Empty file produces zero-valued summary without error
			acc := NewDigestAccumulator()
			return g.writeSummary(acc.Summary(date, topN), outputPath)
		}
		return fmt.Errorf("open input file: %w", err)
	}
	defer f.Close()

	acc := NewDigestAccumulator()
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}
		var ev protocol.RecordedEvent
		if err := json.Unmarshal(line, &ev); err != nil {
			return fmt.Errorf("unmarshal event: %w", err)
		}
		acc.AddEvent(ev)
	}

	if err := scanner.Err(); err != nil {
		return fmt.Errorf("scan file: %w", err)
	}

	return g.writeSummary(acc.Summary(date, topN), outputPath)
}
