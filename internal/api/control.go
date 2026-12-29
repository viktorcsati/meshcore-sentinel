package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
)

type channelResponseItem struct {
	Idx       int    `json:"idx"`
	Name      string `json:"name"`
	AutoReply bool   `json:"auto_reply"`
}

// handleChannels returns discovered radio channels annotated with auto-reply status.
func (s *Server) handleChannels(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	cp, ok := s.provider.(ChannelsProvider)
	if !ok {
		writeJSONError(w, http.StatusNotImplemented, "channels unsupported")
		return
	}

	allowed := make([]string, 0)
	if sp, ok := s.provider.(SettingsProvider); ok {
		if raw, exists := sp.Settings()["allowed_channels"].([]string); exists {
			allowed = raw
		}
	}

	chs := cp.Channels()
	items := make([]channelResponseItem, 0, len(chs))
	for _, ch := range chs {
		auto := false
		for _, a := range allowed {
			if strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(ch.Name)) {
				auto = true
				break
			}
		}
		items = append(items, channelResponseItem{
			Idx:       ch.Idx,
			Name:      ch.Name,
			AutoReply: auto,
		})
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(items)
}

// handleSettings gets or updates runtime auto-reply, safety, and capture configuration.
func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	sp, ok := s.provider.(SettingsProvider)
	if !ok {
		writeJSONError(w, http.StatusNotImplemented, "settings unsupported")
		return
	}

	switch r.Method {
	case http.MethodGet:
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		json.NewEncoder(w).Encode(sp.Settings())
	case http.MethodPost, http.MethodPut:
		var patch map[string]interface{}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384)).Decode(&patch); err != nil {
			writeJSONError(w, http.StatusBadRequest, "invalid json")
			return
		}
		updated, err := sp.UpdateSettings(patch)
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		json.NewEncoder(w).Encode(updated)
	default:
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

// handleSend transmits an operator message on a discovered radio channel slot.
func (s *Server) handleSend(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	sender, ok := s.provider.(MessageSender)
	if !ok {
		writeJSONError(w, http.StatusNotImplemented, "send unsupported")
		return
	}

	var req struct {
		ChannelIdx int    `json:"channel_idx"`
		Text       string `json:"text"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid json")
		return
	}

	if err := sender.SendChannelMessage(req.ChannelIdx, req.Text); err != nil {
		if errors.Is(err, ErrRadioDisconnected) {
			writeJSONError(w, http.StatusConflict, err.Error())
			return
		}
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(map[string]string{"status": "sent"})
}

// handleNodes returns resolved physical node locations known from contacts and adverts.
func (s *Server) handleNodes(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	np, ok := s.provider.(NodesProvider)
	if !ok {
		writeJSONError(w, http.StatusNotImplemented, "nodes unsupported")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(np.Nodes())
}
