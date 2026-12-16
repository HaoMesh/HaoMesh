package model

import "time"

// ProbeResult is one persisted probe observation.
type ProbeResult struct {
	ID            int64
	TenantID      string
	NodeID        string
	VantageID     string
	Level         int
	OK            bool
	LatencyMS     *int
	JitterMS      *int
	ThroughputBPS *int64
	ExitIP        string
	Country       string
	ASN           *int
	IPType        string
	ErrorCode     string
	ErrorMessage  string
	DurationMS    int
	BytesDown     *int64
	BytesUp       *int64
	ProbedAt      time.Time
}

// ChainHop is one ordered hop of an entry -> relay -> exit chain.
type ChainHop struct {
	ID                 string
	TenantID           string
	ChainID            string
	Position           int
	Role               string
	SelectorExpression string
	CreatedAt          time.Time
}

// Chain is an ordered proxy path. Hops resolve to exactly one node per render.
type Chain struct {
	ID        string
	TenantID  string
	Name      string
	Enabled   bool
	Hops      []ChainHop
	CreatedAt time.Time
	UpdatedAt time.Time
}

// CreateChainHopInput carries one hop.
type CreateChainHopInput struct {
	Role       string
	Expression string
}

// CreateChainInput carries a chain ready for insertion.
type CreateChainInput struct {
	Name    string
	Enabled bool
	Hops    []CreateChainHopInput
}

// UpdateChainInput carries optional chain edits.
type UpdateChainInput struct {
	Name        *string
	Enabled     *bool
	Hops        []CreateChainHopInput
	ReplaceHops bool
}

// ChainProbeRequest is one active chain probe request.
type ChainProbeRequest struct {
	ID           string
	TenantID     string
	ChainID      string
	Status       string
	TestURL      string
	RequestedAt  time.Time
	StartedAt    *time.Time
	FinishedAt   *time.Time
	LatencyMS    *int
	ErrorCode    string
	ErrorMessage string
}
