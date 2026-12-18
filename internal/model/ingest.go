package model

import "time"

// Source is a tenant-owned subscription or feed source.
// NameReplacement is one regular-expression rename applied to a node display
// name during ingest.
type NameReplacement struct {
	Pattern     string `json:"pattern"`
	Replacement string `json:"replacement"`
}

type Source struct {
	ID                      string
	TenantID                string
	Name                    string
	NamePrefix              string
	Kind                    string
	URL                     string
	Visibility              string
	TrustClass              string
	Category                string
	RefreshIntervalSec      int
	RefreshCron             string
	ScheduleEnabled         bool
	UserAgent               string
	Headers                 map[string]string
	Note                    string
	NameFilter              string
	NameExclude             string
	ProtocolAllow           []string
	ProtocolDeny            []string
	Logo                    string
	GroupName               string
	ParseUsage              bool
	ParseUsageSet           bool
	InsecureTLS             bool
	RecheckAfterRefresh     bool
	AutoCountry             bool
	NameReplacements        []NameReplacement
	UniqueNames             bool
	ProxyNodeID             string
	Enabled                 bool
	ArchivedAt              *time.Time
	ETag                    string
	LastModified            string
	LastFetchAt             *time.Time
	LastSuccessAt           *time.Time
	LastError               string
	ConsecutiveFailures     int
	QuotaBytes              *int64
	UsedBytes               *int64
	UploadBytes             *int64
	DownloadBytes           *int64
	ExpiresAt               *time.Time
	NoSpeedtest             bool
	ProbeTrafficBudgetBytes *int64
	LatestEntryCount        int
	LatestErrorCount        int
	ActiveSightings         int
	FetchSuccessRate24h     float64
	CreatedAt               time.Time
	UpdatedAt               time.Time
}

// SourceUpdate carries optional source PATCH fields.
type SourceUpdate struct {
	Name                    *string
	Kind                    *string
	NamePrefix              *string
	URL                     *string
	Visibility              *string
	TrustClass              *string
	Category                *string
	RefreshIntervalSec      *int
	RefreshCron             *string
	ScheduleEnabled         *bool
	UserAgent               *string
	Headers                 *map[string]string
	Note                    *string
	NameFilter              *string
	NameExclude             *string
	ProtocolAllow           *[]string
	ProtocolDeny            *[]string
	Logo                    *string
	GroupName               *string
	ParseUsage              *bool
	InsecureTLS             *bool
	RecheckAfterRefresh     *bool
	AutoCountry             *bool
	NameReplacements        *[]NameReplacement
	UniqueNames             *bool
	ProxyNodeID             *string
	Enabled                 *bool
	NoSpeedtest             *bool
	ProbeTrafficBudgetBytes *int64
	Archived                *bool
}

// NodeCountry is one inferred-country update.
type NodeCountry struct {
	NodeID  string
	Country string
}

// NodeName is a node id paired with the best available source name.
type NodeName struct {
	NodeID string
	Name   string
}

// FetchState is the fetch bookkeeping attached to a source.
type FetchState struct {
	FetchedAt           time.Time
	Success             bool
	ETag                string
	LastModified        string
	LastError           string
	ConsecutiveFailures int
	QuotaBytes          *int64
	UsedBytes           *int64
	UploadBytes         *int64
	DownloadBytes       *int64
	ExpiresAt           *time.Time
}

// Snapshot is one stored source payload version.
type Snapshot struct {
	ID          string
	TenantID    string
	SourceID    string
	Status      string
	HTTPStatus  int
	ETag        string
	ContentType string
	ContentHash string
	ContentRef  string
	Content     string
	SizeBytes   int64
	EntryCount  int
	ErrorCount  int
	FetchedAt   time.Time
}

// NodeInput is one ingested canonical node plus sealed credentials.
type NodeInput struct {
	ID            string
	IdentityHash  string
	Protocol      string
	Server        string
	Port          int
	TransportJSON string
	SecurityJSON  string
	MuxJSON       string
	ExtraJSON     string
	DisplayName   string
	Visibility    string
	TrustClass    string

	SecretCiphertext      []byte
	SecretNonce           []byte
	SecretKeyVersion      int
	CredentialFingerprint string
}

// SightingInput is one source sighting for an ingested node.
type SightingInput struct {
	NodeIndex  int
	Name       string
	RawEntry   string
	TrustClass string
	Visibility string
}

// IngestErrorInput is one rejected source entry.
type IngestErrorInput struct {
	RawEntry     string
	ErrorCode    string
	ErrorMessage string
}

// IngestResult summarizes one ingest transaction.
type IngestResult struct {
	Nodes            int
	Sightings        int
	Errors           int
	NodeIDs          []string
	SortNamesUpdated int64
}

// IngestError is one persisted ingest failure.
type IngestError struct {
	ID           int64
	SourceID     string
	RawEntry     string
	ErrorCode    string
	ErrorMessage string
	OccurredAt   time.Time
}
