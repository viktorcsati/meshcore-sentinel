package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/viktorcsati/meshcore-sentinel/internal/config"
	"github.com/viktorcsati/meshcore-sentinel/internal/repeater"
)

type stubRepeaterProvider struct {
	overviews []repeater.Overview
	samples   []repeater.Sample
	pollErr   error
	polledID  string
	upserted  *config.RepeaterConfig
	deletedID string
}

func (s *stubRepeaterProvider) Health() map[string]interface{}       { return map[string]interface{}{"status": "ok"} }
func (s *stubRepeaterProvider) StorageStats() map[string]interface{} { return map[string]interface{}{} }
func (s *stubRepeaterProvider) SummariesDir() string                 { return "" }
func (s *stubRepeaterProvider) EventsDir() string                    { return "" }
func (s *stubRepeaterProvider) Repeaters() []repeater.Overview       { return s.overviews }
func (s *stubRepeaterProvider) RepeaterHistory(id string, hours int) (repeater.Overview, []repeater.Sample, error) {
	if len(s.overviews) == 0 || s.overviews[0].ID != id {
		return repeater.Overview{}, nil, errors.New("not found")
	}
	return s.overviews[0], s.samples, nil
}
func (s *stubRepeaterProvider) PollRepeater(id string) error {
	if s.pollErr != nil {
		return s.pollErr
	}
	s.polledID = id
	return nil
}
func (s *stubRepeaterProvider) UpsertRepeater(rc config.RepeaterConfig) (repeater.Overview, error) {
	cp := rc
	s.upserted = &cp
	return repeater.Overview{ID: rc.ID, Name: rc.Name, PubKey: rc.PubKey, AuthMode: rc.AuthMode, PathMode: rc.PathMode, Path: rc.Path, HasPassword: rc.Password != "", Enabled: rc.Enabled}, nil
}
func (s *stubRepeaterProvider) DeleteRepeater(id string) error {
	s.deletedID = id
	return nil
}

func TestRepeaterEndpointsAndStaticAsset(t *testing.T) {
	tempC := 6.5
	stub := &stubRepeaterProvider{
		overviews: []repeater.Overview{
			{
				ID:              "hu-bu-xiv-furedi",
				Name:            "HU-BU-XIV-Furedi",
				PubKey:          "11447e5798dd9778344468bb2119300338a8a48a9a331eeaae7cff0f1d57d165",
				HasPassword:     true,
				Enabled:         true,
				PollIntervalSec: 3600,
				LastPollAt:      "2027-01-02T12:00:00Z",
				NextPollAt:      "2027-01-02T13:00:00Z",
				Latest:          &repeater.Sample{Timestamp: "2027-01-02T12:00:00Z", RepeaterID: "hu-bu-xiv-furedi", OK: true, BatteryMV: 3910, SoCPct: 71.2, TempC: &tempC},
				Forecast:        repeater.Forecast{Status: "surplus", Summary: "Solar sufficient (+1.2%/day net)"},
			},
		},
		samples: []repeater.Sample{
			{Timestamp: "2027-01-02T12:00:00Z", RepeaterID: "hu-bu-xiv-furedi", OK: true, BatteryMV: 3910, SoCPct: 71.2, TempC: &tempC},
		},
	}

	mux := NewServer(stub, "tok123").NewMux()

	// GET /api/repeaters requires auth and returns no passwords.
	req := httptest.NewRequest(http.MethodGet, "/api/repeaters", nil)
	req.Header.Set("Authorization", "Bearer tok123")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "hu-bu-xiv-furedi") || !strings.Contains(rec.Body.String(), `"next_poll_at":"2027-01-02T13:00:00Z"`) || !strings.Contains(rec.Body.String(), `"poll_interval_sec":3600`) {
		t.Fatalf("GET /api/repeaters failed: %d %s", rec.Code, rec.Body.String())
	}

	// GET /api/repeaters/{id}/history returns repeater + samples.
	reqHist := httptest.NewRequest(http.MethodGet, "/api/repeaters/hu-bu-xiv-furedi/history?hours=24", nil)
	reqHist.Header.Set("Authorization", "Bearer tok123")
	recHist := httptest.NewRecorder()
	mux.ServeHTTP(recHist, reqHist)
	if recHist.Code != http.StatusOK || !strings.Contains(recHist.Body.String(), `"battery_mv":3910`) {
		t.Fatalf("GET history failed: %d %s", recHist.Code, recHist.Body.String())
	}

	// POST /api/repeaters/{id}/poll returns 202 Accepted cleanly.
	reqPoll := httptest.NewRequest(http.MethodPost, "/api/repeaters/hu-bu-xiv-furedi/poll", nil)
	reqPoll.Header.Set("Authorization", "Bearer tok123")
	recPoll := httptest.NewRecorder()
	mux.ServeHTTP(recPoll, reqPoll)
	if recPoll.Code != http.StatusAccepted || stub.polledID != "hu-bu-xiv-furedi" {
		t.Fatalf("POST poll failed: %d %s polled=%q", recPoll.Code, recPoll.Body.String(), stub.polledID)
	}

	// Rate-limited poll returns 429.
	stub.pollErr = errors.New("poll rate-limited: wait 20s")
	recRate := httptest.NewRecorder()
	mux.ServeHTTP(recRate, reqPoll)
	if recRate.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 on rate limit, got %d", recRate.Code)
	}

	// POST /api/repeaters upserts cleanly.
	payload, _ := json.Marshal(config.RepeaterConfig{ID: "r2", Name: "R2", PubKey: "11447e5798dd", PathMode: "custom", Path: "598b,e737", Password: "secret"})
	reqUp := httptest.NewRequest(http.MethodPost, "/api/repeaters", bytes.NewReader(payload))
	reqUp.Header.Set("Authorization", "Bearer tok123")
	recUp := httptest.NewRecorder()
	mux.ServeHTTP(recUp, reqUp)
	if recUp.Code != http.StatusOK || stub.upserted == nil || strings.Contains(recUp.Body.String(), "secret") || !strings.Contains(recUp.Body.String(), `"path_mode":"custom"`) {
		t.Fatalf("POST /api/repeaters leaked password or failed: %d %s", recUp.Code, recUp.Body.String())
	}

	// GET /repeater.js and / return 200 OK with Repeaters tab.
	recJS := httptest.NewRecorder()
	mux.ServeHTTP(recJS, httptest.NewRequest(http.MethodGet, "/repeater.js", nil))
	if recJS.Code != http.StatusOK {
		t.Fatalf("expected GET /repeater.js 200 OK, got %d", recJS.Code)
	}
	recIndex := httptest.NewRecorder()
	mux.ServeHTTP(recIndex, httptest.NewRequest(http.MethodGet, "/", nil))
	if recIndex.Code != http.StatusOK || !strings.Contains(recIndex.Body.String(), `data-tab="repeaters"`) || !strings.Contains(recIndex.Body.String(), `id="rep-next-poll"`) || !strings.Contains(recIndex.Body.String(), `id="rep-cfg-interval-preset"`) || !strings.Contains(recIndex.Body.String(), `id="rep-cfg-interval-min"`) || !strings.Contains(recIndex.Body.String(), `id="rep-cfg-path-mode"`) || !strings.Contains(recIndex.Body.String(), `id="rep-cfg-auth-mode"`) {
		t.Fatalf("expected Repeaters tab, next poll badge, interval selector, auth selector, and path selector in index.html, got %d", recIndex.Code)
	}
}
