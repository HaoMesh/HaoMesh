package model

import "time"

// Member is one tenant membership row joined with its user account.
type Member struct {
	UserID      string
	Email       string
	DisplayName string
	Role        string
	Status      string
	CreatedAt   time.Time
	LastLoginAt *time.Time
}

const (
	MemberRoleOwner  = "owner"
	MemberRoleAdmin  = "admin"
	MemberRoleMember = "member"
	MemberRoleViewer = "viewer"

	MemberStatusActive   = "active"
	MemberStatusInvited  = "invited"
	MemberStatusDisabled = "disabled"
)

func ValidMemberRole(role string) bool {
	switch role {
	case MemberRoleOwner, MemberRoleAdmin, MemberRoleMember, MemberRoleViewer:
		return true
	default:
		return false
	}
}

func ValidMemberStatus(status string) bool {
	switch status {
	case MemberStatusActive, MemberStatusInvited, MemberStatusDisabled:
		return true
	default:
		return false
	}
}
