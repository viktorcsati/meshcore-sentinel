package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/viktorcsati/meshcore-sentinel/internal/config"
)

func (s *Server) handleRepeaters(w http.ResponseWriter, r *http.Request) {
	rp, ok := s.provider.(RepeatersProvider)
	if !ok {
		writeJSONError(w, http.StatusNotImplemented, "repeaters unsupported")
		return
	}
	switch r.Method {
	case http.MethodGet:
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		json.NewEncoder(w).Encode(rp.Repeaters())
	case http.MethodPost, http.MethodPut:
		var rc config.RepeaterConfig
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&rc); err != nil {
			writeJSONError(w, http.StatusBadRequest, "invalid json")
			return
		}
		ov, err := rp.UpsertRepeater(rc)
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		json.NewEncoder(w).Encode(ov)
	default:
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Server) handleRepeaterSubroute(w http.ResponseWriter, r *http.Request) {
	rp, ok := s.provider.(RepeatersProvider)
	if !ok {
		writeJSONError(w, http.StatusNotImplemented, "repeaters unsupported")
		return
	}
	rest := strings.TrimPrefix(r.URL.Path, "/api/repeaters/")
	rest = strings.Trim(rest, "/")
	if rest == "" {
		s.handleRepeaters(w, r)
		return
	}
	parts := strings.Split(rest, "/")
	id := parts[0]

	if len(parts) == 1 && r.Method == http.MethodDelete {
		if err := rp.DeleteRepeater(id); err != nil {
			writeJSONError(w, http.StatusNotFound, err.Error())
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		json.NewEncoder(w).Encode(map[string]string{"status": "deleted", "id": id})
		return
	}

	if len(parts) == 2 && parts[1] == "history" && r.Method == http.MethodGet {
		hours := 168
		if raw := strings.TrimSpace(r.URL.Query().Get("hours")); raw != "" {
			if n, err := strconv.Atoi(raw); err == nil && n > 0 {
				hours = n
			}
		}
		ov, samples, err := rp.RepeaterHistory(id, hours)
		if err != nil {
			writeJSONError(w, http.StatusNotFound, err.Error())
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		json.NewEncoder(w).Encode(map[string]any{
			"repeater": ov,
			"samples":  samples,
		})
		return
	}

	if len(parts) == 2 && parts[1] == "poll" && r.Method == http.MethodPost {
		if err := rp.PollRepeater(id); err != nil {
			msg := err.Error()
			switch {
			case errors.Is(err, ErrRadioDisconnected):
				writeJSONError(w, http.StatusConflict, msg)
			case strings.Contains(msg, "rate-limited"):
				writeJSONError(w, http.StatusTooManyRequests, msg)
			case strings.Contains(msg, "not found"):
				writeJSONError(w, http.StatusNotFound, msg)
			default:
				writeJSONError(w, http.StatusBadRequest, msg)
			}
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusAccepted)
		json.NewEncoder(w).Encode(map[string]string{"status": "queued", "id": id})
		return
	}

	writeJSONError(w, http.StatusNotFound, "unknown repeater endpoint")
}
