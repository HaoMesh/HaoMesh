package model

import "time"

// UsageRow is one user's aggregated gateway traffic for one UTC day.
type UsageRow struct {
	Username      string
	UploadBytes   int64
	DownloadBytes int64
	Connections   int64
	UsageDate     time.Time
}

// TotalBytes is upload plus download.
func (r UsageRow) TotalBytes() int64 {
	return r.UploadBytes + r.DownloadBytes
}

// ConnectionLog is one observed gateway connection. StartedAt and EndedAt are
// nil when the controller did not report them or the connection is still open.
type ConnectionLog struct {
	ConnectionID  string
	Username      string
	StartedAt     *time.Time
	LastSeenAt    time.Time
	EndedAt       *time.Time
	UploadBytes   int64
	DownloadBytes int64
}

// TotalBytes is upload plus download.
func (c ConnectionLog) TotalBytes() int64 {
	return c.UploadBytes + c.DownloadBytes
}

// ConnectionLogInput is a controller snapshot for one connection. Byte counters
// are cumulative totals, not deltas.
type ConnectionLogInput struct {
	ConnectionID  string
	Username      string
	StartedAt     *time.Time
	UploadBytes   int64
	DownloadBytes int64
	LastSeenAt    time.Time
}

// SourceUsage is one source's probe budget configuration and UTC-day usage.
type SourceUsage struct {
	SourceID    string
	Name        string
	NoSpeedtest bool
	LimitBytes  *int64
	UsedBytes   int64
}

const (
	// DefaultConnectionLogLimit is used when a caller asks for zero rows.
	DefaultConnectionLogLimit = 50
	// MaxConnectionLogLimit caps a recent-connections query.
	MaxConnectionLogLimit = 500
)
