package api

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"net/http"
	"strings"
	"time"

	"haomesh/internal/auth"
	"haomesh/internal/model"
)

type memberResponse struct {
	UserID      string `json:"userId"`
	Email       string `json:"email"`
	DisplayName string `json:"displayName"`
	Role        string `json:"role"`
	Status      string `json:"status"`
	CreatedAt   string `json:"createdAt"`
	LastLoginAt string `json:"lastLoginAt,omitempty"`
}

type createMemberRequest struct {
	Email       string `json:"email"`
	DisplayName string `json:"displayName"`
	Role        string `json:"role"`
	Password    string `json:"password,omitempty"`
}

type updateMemberRequest struct {
	Role   *string `json:"role"`
	Status *string `json:"status"`
}

func toMemberResponse(m model.Member) memberResponse {
	out := memberResponse{
		UserID: m.UserID, Email: m.Email, DisplayName: m.DisplayName,
		Role: m.Role, Status: m.Status, CreatedAt: m.CreatedAt.UTC().Format(time.RFC3339),
	}
	if m.LastLoginAt != nil {
		out.LastLoginAt = m.LastLoginAt.UTC().Format(time.RFC3339)
	}
	return out
}

func memberAdminAllowed(r *http.Request) bool {
	principal, ok := principalFrom(r.Context())
	if !ok {
		return false
	}
	switch principal.Role {
	case model.MemberRoleOwner, model.MemberRoleAdmin:
		return true
	default:
		return false
	}
}

// siteNameForInvite resolves the configured site name for invitation copy.
func (s *Server) siteNameForInvite(r *http.Request) string {
	if s.systemSettings != nil {
		if sys, err := s.systemSettings.Get(r.Context()); err == nil && strings.TrimSpace(sys.SiteName) != "" {
			return strings.TrimSpace(sys.SiteName)
		}
	}
	return "HaoMesh"
}

func callerMemberRole(r *http.Request) string {
	principal, ok := principalFrom(r.Context())
	if !ok {
		return ""
	}
	return principal.Role
}

func (s *Server) handleListMembers(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	members, err := s.appSvc.ListMembers(r.Context(), scope)
	if err != nil {
		s.writeStoreError(w, r, err)
		return
	}
	out := make([]memberResponse, 0, len(members))
	for _, member := range members {
		out = append(out, toMemberResponse(member))
	}
	writeJSON(w, http.StatusOK, map[string]any{"members": out})
}

func (s *Server) handleCreateMember(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	if !memberAdminAllowed(r) {
		writeAPIError(w, r, http.StatusForbidden, "forbidden", "only owners or admins can add members")
		return
	}
	var req createMemberRequest
	if err := readJSON(w, r, &req); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	email := strings.ToLower(strings.TrimSpace(req.Email))
	if email == "" || !strings.Contains(email, "@") {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_email", "email is required")
		return
	}
	password := req.Password
	temporary := false
	if password == "" {
		buf := make([]byte, 12)
		if _, err := rand.Read(buf); err != nil {
			writeAPIError(w, r, http.StatusInternalServerError, "internal_error", "internal server error")
			return
		}
		password = base64.RawURLEncoding.EncodeToString(buf)
		temporary = true
	}
	if err := auth.ValidatePassword(password, email); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_password", err.Error())
		return
	}
	hash, err := auth.HashPassword(password)
	if err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "internal_error", "internal server error")
		return
	}
	role := strings.ToLower(strings.TrimSpace(req.Role))
	if role == "" {
		role = model.MemberRoleMember
	}
	if role == model.MemberRoleOwner && callerMemberRole(r) != model.MemberRoleOwner {
		writeAPIError(w, r, http.StatusForbidden, "forbidden", "only owners can grant the owner role")
		return
	}
	member, err := s.appSvc.CreateMember(r.Context(), scope, email, req.DisplayName, role, hash)
	if err != nil {
		if strings.Contains(err.Error(), "already") {
			writeAPIError(w, r, http.StatusConflict, "member_exists", err.Error())
			return
		}
		writeAPIError(w, r, http.StatusBadRequest, "invalid_member", err.Error())
		return
	}
	out := toMemberResponse(*member)
	payload := map[string]any{"member": out}
	if temporary {
		payload["temporaryPassword"] = password
	}
	inviteSent := false
	if s.mailer.Enabled() {
		body := strings.Join([]string{
			"You have been invited to " + s.siteNameForInvite(r) + ".",
			"",
			"Sign in with this email address: " + out.Email,
			"Temporary password: " + password,
			"",
			"Change the password after signing in.",
		}, "\r\n")
		ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
		err := s.mailer.Send(ctx, out.Email, "You are invited to "+s.siteNameForInvite(r), body)
		cancel()
		if err != nil {
			s.logger.Warn("member invite email failed", "member_id", out.UserID, "error", err)
		} else {
			inviteSent = true
		}
	}
	payload["inviteEmailSent"] = inviteSent
	writeJSON(w, http.StatusCreated, payload)
}

func (s *Server) handleUpdateMember(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	if !memberAdminAllowed(r) {
		writeAPIError(w, r, http.StatusForbidden, "forbidden", "only owners or admins can update members")
		return
	}
	var req updateMemberRequest
	if err := readJSON(w, r, &req); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	principal, _ := principalFrom(r.Context())
	target, err := s.appSvc.GetMember(r.Context(), scope, r.PathValue("id"))
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			writeAPIError(w, r, http.StatusNotFound, "not_found", "member not found")
			return
		}
		s.writeStoreError(w, r, err)
		return
	}
	if principal.User.ID == target.UserID {
		writeAPIError(w, r, http.StatusBadRequest, "cannot_modify_self", "you cannot change your own role or status")
		return
	}
	if principal.Role != model.MemberRoleOwner {
		if target.Role == model.MemberRoleOwner {
			writeAPIError(w, r, http.StatusForbidden, "forbidden", "only owners can modify another owner")
			return
		}
		if req.Role != nil && strings.ToLower(strings.TrimSpace(*req.Role)) == model.MemberRoleOwner {
			writeAPIError(w, r, http.StatusForbidden, "forbidden", "only owners can grant the owner role")
			return
		}
	}
	member, err := s.appSvc.UpdateMember(r.Context(), scope, r.PathValue("id"), req.Role, req.Status)
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			writeAPIError(w, r, http.StatusNotFound, "not_found", "member not found")
			return
		}
		writeAPIError(w, r, http.StatusBadRequest, "invalid_member", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"member": toMemberResponse(*member)})
}

func (s *Server) handleDeleteMember(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	if !memberAdminAllowed(r) {
		writeAPIError(w, r, http.StatusForbidden, "forbidden", "only owners or admins can remove members")
		return
	}
	if principal, ok := principalFrom(r.Context()); ok && principal.User.ID == r.PathValue("id") {
		writeAPIError(w, r, http.StatusBadRequest, "cannot_remove_self", "you cannot remove your own membership")
		return
	}
	if err := s.appSvc.DeleteMember(r.Context(), scope, r.PathValue("id")); err != nil {
		if errors.Is(err, model.ErrNotFound) {
			writeAPIError(w, r, http.StatusNotFound, "not_found", "member not found")
			return
		}
		if strings.Contains(err.Error(), "last owner") {
			writeAPIError(w, r, http.StatusConflict, "last_owner", "cannot remove the last owner")
			return
		}
		writeAPIError(w, r, http.StatusBadRequest, "invalid_member", err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
