package model

import "time"

// ConfigVersion is one immutable rendered engine config. Ciphertext and nonce
// are opaque here; the API uses internal/secret with
// ConfigVersionAssociatedData(tenantID, id) to seal and open them. Content is
// never returned by an HTTP endpoint in this slice.
type ConfigVersion struct {
	ID                string
	TenantID          string
	ResourceType      string
	ResourceID        string
	Engine            string
	Version           int
	ContentRef        string
	ContentCiphertext []byte
	ContentNonce      []byte
	KeyVersion        int
	Checksum          string
	Status            string
	Error             string
	CreatedAt         time.Time
	ActivatedAt       *time.Time
}

// CreateConfigVersionInput carries an already sealed config. ID is optional;
// the API sets it before sealing because the id is part of the associated
// data. When ContentRef is empty the store writes the conventional "db:<id>".
type CreateConfigVersionInput struct {
	ID                string
	ResourceType      string
	ResourceID        string
	Engine            string
	ContentCiphertext []byte
	ContentNonce      []byte
	KeyVersion        int
	Checksum          string
	ContentRef        string
}

// RuntimeBinding is the desired and last observed state of one resource's
// runtime. ConfigVersionID is the target version for a pending apply or
// rollback, and the last applied version otherwise.
type RuntimeBinding struct {
	ID              string
	TenantID        string
	ResourceType    string
	ResourceID      string
	RuntimeType     string
	RuntimeID       string
	ConfigVersionID string
	DesiredAction   string
	Status          string
	LastError       string
	LastHealthAt    *time.Time
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

// RuntimeEvent records one immutable desired-state request or observed
// reconciliation transition for a gateway resource.
type RuntimeEvent struct {
	ID              string
	TenantID        string
	ResourceType    string
	ResourceID      string
	ResourceName    string
	Engine          string
	Action          string
	Status          string
	ConfigVersionID string
	Version         int
	RuntimeID       string
	Message         string
	OccurredAt      time.Time
}

// RuntimePlanInput is one already-sealed config version plus its desired
// binding, prepared by the API layer so the store never needs the secret key.
// ConfigVersionID must be chosen before sealing: it is part of the AEAD
// associated data.
type RuntimePlanInput struct {
	PoolID            string
	ConfigVersionID   string
	Engine            string
	ContentCiphertext []byte
	ContentNonce      []byte
	KeyVersion        int
	Checksum          string
}

// RuntimePlanResult pairs the version and binding written for one input, in
// the same order as the inputs.
type RuntimePlanResult struct {
	Binding       *RuntimeBinding
	ConfigVersion *ConfigVersion
}
