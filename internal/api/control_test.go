package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/viktorcsati/meshcore-sentinel/internal/protocol"
)

type mockControlProvider struct {
	mockStatusProvider
	channels     []protocol.ChannelInfo
	settings     map[string]interface{}
	disconnected bool
	lastSentIdx  int
	lastSentText string
}

func (m *mockControlProvider) Channels() []protocol.ChannelInfo {
	return m.channels
}

func (m *mockControlProvider) Settings() map[string]interface{} {
	return m.settings
}

func (m *mockControlProvider) UpdateSettings(patch map[string]interface{}) (map[string]interface{}, error) {
	if v, ok := patch["max_reply_bytes"].(float64); ok && v > 150 {
		return nil, ErrRadioDisconnected // simulate validation failure
	}
	for k, v := range patch {
		m.settings[k] = v
	}
	return m.settings, nil
}

func (m *mockControlProvider) SendChannelMessage(channelIdx int, text string) error {
	if m.disconnected {
		return ErrRadioDisconnected
	}
	m.lastSentIdx = channelIdx
	m.lastSentText = text
	return nil
}

func (m *mockControlProvider) Nodes() interface{} {
	return []map[string]interface{}{
		{"public_key": "810de991", "name": "Savoy", "town": "Budapest", "country": "Hungary", "country_code": "HU"},
	}
}

func TestControlEndpointsChannelsSettingsSend(t *testing.T) {
	p := &mockControlProvider{
		mockStatusProvider: mockStatusProvider{eventsDir: t.TempDir(), summariesDir: t.TempDir()},
		channels: []protocol.ChannelInfo{
			{Idx: 0, Name: "Public"},
			{Idx: 5, Name: "#ping"},
		},
		settings: map[string]interface{}{
			"observe_only":     true,
			"allowed_channels": []string{"#ping"},
		},
	}
	srv := NewServer(p, "secret")
	ts := httptest.NewServer(srv.NewMux())
	defer ts.Close()

	// Unauthenticated request rejected.
	rUnauth, err := http.Get(ts.URL + "/api/channels")
	if err != nil {
		t.Fatal(err)
	}
	rUnauth.Body.Close()
	if rUnauth.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", rUnauth.StatusCode)
	}

	// GET /api/channels annotates auto_reply properly.
	req, _ := http.NewRequest("GET", ts.URL+"/api/channels", nil)
	req.Header.Set("Authorization", "Bearer secret")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var chs []struct {
		Idx       int    `json:"idx"`
		Name      string `json:"name"`
		AutoReply bool   `json:"auto_reply"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&chs); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if len(chs) != 2 || chs[0].AutoReply || !chs[1].AutoReply {
		t.Fatalf("unexpected /api/channels payload: %+v", chs)
	}

	// POST /api/settings updates observe_only.
	reqSet, _ := http.NewRequest("POST", ts.URL+"/api/settings", bytes.NewBufferString(`{"observe_only":false}`))
	reqSet.Header.Set("Authorization", "Bearer secret")
	reqSet.Header.Set("Content-Type", "application/json")
	respSet, err := http.DefaultClient.Do(reqSet)
	if err != nil {
		t.Fatal(err)
	}
	var gotSettings map[string]interface{}
	_ = json.NewDecoder(respSet.Body).Decode(&gotSettings)
	respSet.Body.Close()
	if respSet.StatusCode != http.StatusOK || gotSettings["observe_only"] != false {
		t.Fatalf("unexpected /api/settings response (%d): %+v", respSet.StatusCode, gotSettings)
	}

	// POST /api/send while connected -> 200 OK.
	reqSend, _ := http.NewRequest("POST", ts.URL+"/api/send", bytes.NewBufferString(`{"channel_idx":5,"text":"ping test"}`))
	reqSend.Header.Set("Authorization", "Bearer secret")
	reqSend.Header.Set("Content-Type", "application/json")
	respSend, err := http.DefaultClient.Do(reqSend)
	if err != nil {
		t.Fatal(err)
	}
	respSend.Body.Close()
	if respSend.StatusCode != http.StatusOK || p.lastSentIdx != 5 || p.lastSentText != "ping test" {
		t.Fatalf("unexpected /api/send result status=%d idx=%d text=%q", respSend.StatusCode, p.lastSentIdx, p.lastSentText)
	}

	// POST /api/send while disconnected -> 409 Conflict.
	p.disconnected = true
	reqSend2, _ := http.NewRequest("POST", ts.URL+"/api/send", bytes.NewBufferString(`{"channel_idx":0,"text":"hi"}`))
	reqSend2.Header.Set("Authorization", "Bearer secret")
	reqSend2.Header.Set("Content-Type", "application/json")
	respSend2, err := http.DefaultClient.Do(reqSend2)
	if err != nil {
		t.Fatal(err)
	}
	respSend2.Body.Close()
	if respSend2.StatusCode != http.StatusConflict {
		t.Fatalf("expected 409 when disconnected, got %d", respSend2.StatusCode)
	}

	// GET /api/nodes returns resolved physical node directory.
	reqNodes, _ := http.NewRequest("GET", ts.URL+"/api/nodes", nil)
	reqNodes.Header.Set("Authorization", "Bearer secret")
	respNodes, err := http.DefaultClient.Do(reqNodes)
	if err != nil {
		t.Fatal(err)
	}
	var gotNodes []map[string]interface{}
	_ = json.NewDecoder(respNodes.Body).Decode(&gotNodes)
	respNodes.Body.Close()
	if respNodes.StatusCode != http.StatusOK || len(gotNodes) != 1 || gotNodes[0]["town"] != "Budapest" {
		t.Fatalf("unexpected /api/nodes response (%d): %+v", respNodes.StatusCode, gotNodes)
	}
}
