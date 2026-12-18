package api

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"haomesh/internal/model"
)

type shareDeviceResponse struct {
	DeviceHash string `json:"deviceHash"`
	Label      string `json:"label"`
	CreatedAt  string `json:"createdAt"`
}

type addShareDeviceRequest struct {
	DeviceHash string `json:"deviceHash"`
	Label      string `json:"label"`
}

func (s *Server) handleListShareDevices(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	devices, err := s.appSvc.ListShareDevices(r.Context(), scope, r.PathValue("id"))
	if err != nil {
		s.writeShareMutationError(w, r, "list share devices", err, false)
		return
	}
	out := make([]shareDeviceResponse, 0, len(devices))
	for _, d := range devices {
		out = append(out, shareDeviceResponse{
			DeviceHash: d.DeviceHash, Label: d.Label, CreatedAt: d.CreatedAt.UTC().Format(time.RFC3339),
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"devices": out})
}

func (s *Server) handleAddShareDevice(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	var req addShareDeviceRequest
	if err := readJSON(w, r, &req); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if strings.TrimSpace(req.DeviceHash) == "" {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_device_hash", "deviceHash is required")
		return
	}
	if err := s.appSvc.AddShareDevice(r.Context(), scope, r.PathValue("id"), req.DeviceHash, req.Label); err != nil {
		if errors.Is(err, model.ErrNotFound) {
			writeAPIError(w, r, http.StatusNotFound, "not_found", "share not found")
			return
		}
		writeAPIError(w, r, http.StatusBadRequest, "invalid_device_hash", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleDeleteShareDevice(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	if err := s.appSvc.DeleteShareDevice(r.Context(), scope, r.PathValue("id"), r.PathValue("hash")); err != nil {
		if errors.Is(err, model.ErrNotFound) {
			writeAPIError(w, r, http.StatusNotFound, "not_found", "device binding not found")
			return
		}
		writeAPIError(w, r, http.StatusBadRequest, "invalid_device_hash", err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
