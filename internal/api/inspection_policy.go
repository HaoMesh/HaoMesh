package api

import (
	"errors"
	"haomesh/internal/model"
	"net/http"
	"strings"
	"time"
)

type inspectionPolicyResponse struct {
	Concurrency        int    `json:"concurrency"`
	NodeIntervalMs     int    `json:"nodeIntervalMs"`
	PaidConcurrency    int    `json:"paidConcurrency"`
	PaidIntervalMs     int    `json:"paidIntervalMs"`
	FreeConcurrency    int    `json:"freeConcurrency"`
	StrictConnectivity bool   `json:"strictConnectivity"`
	GoogleVerifyURL    string `json:"googleVerifyUrl"`
	PayloadVerifyURL   string `json:"payloadVerifyUrl"`
	PresetID           string `json:"presetId"`
	SourceLabel        string `json:"sourceLabel,omitempty"`
	SourceURL          string `json:"sourceUrl,omitempty"`
	UpdatedAt          string `json:"updatedAt,omitempty"`
}

type inspectionPolicyPresetResponse struct {
	ID                 string `json:"id"`
	Name               string `json:"name"`
	Description        string `json:"description"`
	Concurrency        int    `json:"concurrency"`
	NodeIntervalMs     int    `json:"nodeIntervalMs"`
	PaidConcurrency    int    `json:"paidConcurrency"`
	PaidIntervalMs     int    `json:"paidIntervalMs"`
	FreeConcurrency    int    `json:"freeConcurrency"`
	StrictConnectivity bool   `json:"strictConnectivity"`
	GoogleVerifyURL    string `json:"googleVerifyUrl"`
	PayloadVerifyURL   string `json:"payloadVerifyUrl"`
	SourceLabel        string `json:"sourceLabel"`
	SourceURL          string `json:"sourceUrl"`
}

type updateInspectionPolicyRequest struct {
	PresetID           string  `json:"presetId"`
	Concurrency        *int    `json:"concurrency"`
	NodeIntervalMs     *int    `json:"nodeIntervalMs"`
	PaidConcurrency    *int    `json:"paidConcurrency"`
	PaidIntervalMs     *int    `json:"paidIntervalMs"`
	FreeConcurrency    *int    `json:"freeConcurrency"`
	StrictConnectivity *bool   `json:"strictConnectivity"`
	GoogleVerifyURL    *string `json:"googleVerifyUrl"`
	PayloadVerifyURL   *string `json:"payloadVerifyUrl"`
	SourceLabel        *string `json:"sourceLabel"`
	SourceURL          *string `json:"sourceUrl"`
}

func toInspectionPolicyResponse(p model.InspectionPolicy) inspectionPolicyResponse {
	resp := inspectionPolicyResponse{
		Concurrency:        p.Concurrency,
		NodeIntervalMs:     p.NodeIntervalMs,
		PaidConcurrency:    p.PaidConcurrency,
		PaidIntervalMs:     p.PaidIntervalMs,
		FreeConcurrency:    p.FreeConcurrency,
		StrictConnectivity: p.StrictConnectivity,
		GoogleVerifyURL:    p.GoogleVerifyURL,
		PayloadVerifyURL:   p.PayloadVerifyURL,
		PresetID:           p.PresetID,
		SourceLabel:        p.SourceLabel,
		SourceURL:          p.SourceURL,
	}
	if !p.UpdatedAt.IsZero() {
		resp.UpdatedAt = p.UpdatedAt.UTC().Format(time.RFC3339)
	}
	return resp
}

func toInspectionPolicyPresetsResponse() []inspectionPolicyPresetResponse {
	list := model.BuiltinInspectionPolicyPresets()
	out := make([]inspectionPolicyPresetResponse, 0, len(list))
	for _, item := range list {
		out = append(out, inspectionPolicyPresetResponse{
			ID:                 item.ID,
			Name:               item.Name,
			Description:        item.Description,
			Concurrency:        item.Concurrency,
			NodeIntervalMs:     item.NodeIntervalMs,
			PaidConcurrency:    item.PaidConcurrency,
			PaidIntervalMs:     item.PaidIntervalMs,
			FreeConcurrency:    item.FreeConcurrency,
			StrictConnectivity: item.StrictConnectivity,
			GoogleVerifyURL:    item.GoogleVerifyURL,
			PayloadVerifyURL:   item.PayloadVerifyURL,
			SourceLabel:        item.SourceLabel,
			SourceURL:          item.SourceURL,
		})
	}
	return out
}

func (s *Server) handleGetInspectionPolicy(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	policy, err := s.inspectCenter.GetPolicy(r.Context(), scope)
	if err != nil {
		s.writeStoreError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"policy":  toInspectionPolicyResponse(policy),
		"presets": toInspectionPolicyPresetsResponse(),
	})
}

func (s *Server) handleUpdateInspectionPolicy(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	var req updateInspectionPolicyRequest
	if err := readJSON(w, r, &req); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	cur, err := s.inspectCenter.GetPolicy(r.Context(), scope)
	if err != nil {
		s.writeStoreError(w, r, err)
		return
	}
	in := model.UpsertInspectionPolicyInput{
		Concurrency:        cur.Concurrency,
		NodeIntervalMs:     cur.NodeIntervalMs,
		PaidConcurrency:    cur.PaidConcurrency,
		PaidIntervalMs:     cur.PaidIntervalMs,
		FreeConcurrency:    cur.FreeConcurrency,
		StrictConnectivity: cur.StrictConnectivity,
		GoogleVerifyURL:    cur.GoogleVerifyURL,
		PayloadVerifyURL:   cur.PayloadVerifyURL,
		PresetID:           cur.PresetID,
		SourceLabel:        cur.SourceLabel,
		SourceURL:          cur.SourceURL,
	}

	if pid := strings.TrimSpace(req.PresetID); pid != "" {
		in.PresetID = pid
		for _, preset := range model.BuiltinInspectionPolicyPresets() {
			if preset.ID == pid {
				in.Concurrency = preset.Concurrency
				in.NodeIntervalMs = preset.NodeIntervalMs
				in.PaidConcurrency = preset.PaidConcurrency
				in.PaidIntervalMs = preset.PaidIntervalMs
				in.FreeConcurrency = preset.FreeConcurrency
				in.StrictConnectivity = preset.StrictConnectivity
				in.GoogleVerifyURL = preset.GoogleVerifyURL
				in.PayloadVerifyURL = preset.PayloadVerifyURL
				in.SourceLabel = preset.SourceLabel
				in.SourceURL = preset.SourceURL
				break
			}
		}
	}
	if req.Concurrency != nil {
		in.Concurrency = *req.Concurrency
	}
	if req.NodeIntervalMs != nil {
		in.NodeIntervalMs = *req.NodeIntervalMs
	}
	if req.PaidConcurrency != nil {
		in.PaidConcurrency = *req.PaidConcurrency
	}
	if req.PaidIntervalMs != nil {
		in.PaidIntervalMs = *req.PaidIntervalMs
	}
	if req.FreeConcurrency != nil {
		in.FreeConcurrency = *req.FreeConcurrency
	}
	if req.StrictConnectivity != nil {
		in.StrictConnectivity = *req.StrictConnectivity
	}
	if req.GoogleVerifyURL != nil {
		in.GoogleVerifyURL = *req.GoogleVerifyURL
	}
	if req.PayloadVerifyURL != nil {
		in.PayloadVerifyURL = *req.PayloadVerifyURL
	}
	if req.SourceLabel != nil {
		in.SourceLabel = *req.SourceLabel
	}
	if req.SourceURL != nil {
		in.SourceURL = *req.SourceURL
	}

	saved, err := s.inspectCenter.UpsertPolicy(r.Context(), scope, in)
	if err != nil {
		if errors.Is(err, model.ErrInvalidInspectionPolicy) {
			writeAPIError(w, r, http.StatusBadRequest, "invalid_policy", err.Error())
			return
		}
		s.writeStoreError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"policy":  toInspectionPolicyResponse(saved),
		"presets": toInspectionPolicyPresetsResponse(),
	})
}
