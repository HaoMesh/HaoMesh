package model

import (
	"errors"
	"fmt"
	"time"
)

// Share selection modes.
const (
	ShareSelectionManual  = "manual"
	ShareSelectionDynamic = "dynamic"
	ShareSelectionHybrid  = "hybrid"
)

const (
	// DeviceLimitWindow is the trailing window used for distinct-device counts.
	DeviceLimitWindow = 24 * time.Hour
	MaxShareDevices   = 10000
	// MaxShareLatencyMs caps the per-share latency filter (10 minutes).
	MaxShareLatencyMs = 600000
)

var (
	// ErrInvalidShare covers merged-field validation for create/update. The API
	// maps it to 400; callers must not treat it as a storage failure.
	ErrInvalidShare = errors.New("invalid share")
	// ErrShareRevoked and ErrShareExpired are state conflicts for mutations
	// that would hand out a capability the owner already disabled.
	ErrShareRevoked       = errors.New("share is revoked")
	ErrShareExpired       = errors.New("share is expired")
	ErrSavedQueryNotFound = fmt.Errorf("%w: saved query not found", ErrNotFound)

	ErrInvalidDeliveryTemplate  = errors.New("invalid delivery template")
	ErrDeliveryTemplateConflict = errors.New("delivery template name already exists")

	// ErrRouteRuleNameExists means another rule in the same tenant already
	// uses the requested name. The unique constraint is the authority.
	ErrRouteRuleNameExists = errors.New("route rule name already exists")
	// ErrUnsupportedRouteTarget is returned for a target type this slice does
	// not implement. chain is deferred until P5-3 persists chain min trust.
	ErrUnsupportedRouteTarget = errors.New("unsupported route target")
	// ErrRouteTrustMismatch means the target pool may select nodes weaker than
	// the rule requires. The pool's floor must be at least as strict as the
	// rule's min_trust_class (pool rank <= rule rank).
	ErrRouteTrustMismatch = errors.New("target trust floor is weaker than the route rule requirement")
	// ErrInvalidRouteRule wraps request validation failures so the API can
	// answer 400 while keeping internal database errors as 500.
	ErrInvalidRouteRule = errors.New("invalid route rule")

	// ErrRuleNameExists means another rule in the same tenant already uses the
	// requested name. The database unique constraint is the authority.
	ErrRuleNameExists = errors.New("tag rule name already exists")

	// ErrHostExists is returned when a hostname is already pinned for the same
	// tenant and scope. The expression unique index is the authority.
	ErrHostExists = errors.New("host entry already exists")
	// ErrHostScopeTargetNotFound wraps ErrNotFound so existing callers still
	// treat a missing pool/share target as "not found" while the API can tell
	// it apart from a missing host entry.
	ErrHostScopeTargetNotFound = fmt.Errorf("%w: host scope target not found", ErrNotFound)
)

const (
	MinTagRulePriority = -1000
	MaxTagRulePriority = 1000
)

// ShareDeviceAtLimit is the pure decision helper for the public endpoint:
// unlimited shares never block, and access is denied only after the number of
// distinct successful devices exceeds the configured cap.
func ShareDeviceAtLimit(distinct, maxDevices int) bool {
	return maxDevices > 0 && distinct > maxDevices
}
