// Package share renders tokenized subscription exports from canonical nodes.
//
// A share never stores credentials in plaintext: node credentials live only in
// the encrypted node_secrets table and are opened with the dedicated node
// secret key immediately before rendering. Tokens and credentials are never
// logged.
package share

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sort"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"haomesh/internal/chain"
	"haomesh/internal/credential"
	"haomesh/internal/domain"
	"haomesh/internal/host"
	"haomesh/internal/model"
	"haomesh/internal/protocol"
	"haomesh/internal/tenancy"
)

const (
	// TokenBytes is the entropy of a subscription token.
	TokenBytes = 32
	// MaxDocumentBytes is a hard ceiling on one rendered subscription body.
	MaxDocumentBytes = 32 << 20

	clashContentType   = "text/yaml; charset=utf-8"
	singboxContentType = "application/json; charset=utf-8"
	textContentType    = "text/plain; charset=utf-8"
)

// ErrDocumentTooLarge is returned when a rendered subscription exceeds
// MaxDocumentBytes.
var ErrDocumentTooLarge = errors.New("share: rendered document exceeds size limit")

// Document is one rendered subscription body plus its HTTP metadata.
type Document struct {
	Content     []byte
	ContentType string
	// ETag is a quoted strong validator, suitable for the ETag header.
	ETag      string
	Format    string
	NodeCount int
	NodeNames []string
}

// RenderNode is a canonical node with the stable presentation fields used for
// export naming and ordering.
type RenderNode struct {
	ID               string
	DisplayName      string
	Node             *domain.Node
	DialerProxy      string
	HiddenFromGroups bool
	Tags             []string
	Country          string
	ChainID          string
}

// ShareStore reads and updates share records and node sets.
type ShareStore interface {
	Create(ctx context.Context, scope tenancy.Scope, in model.CreateShareInput) (*model.Share, error)
	List(ctx context.Context, scope tenancy.Scope) ([]model.Share, error)
	Get(ctx context.Context, scope tenancy.Scope, id string) (*model.Share, error)
	Delete(ctx context.Context, scope tenancy.Scope, id string) error
	Revoke(ctx context.Context, scope tenancy.Scope, id string) error
	Update(ctx context.Context, scope tenancy.Scope, id string, in model.UpdateShareInput) (*model.Share, error)
	RotateToken(ctx context.Context, scope tenancy.Scope, id, hash, prefix string) (*model.Share, error)
	ShareNodes(ctx context.Context, scope tenancy.Scope, expression string, maxNodes int, allowPaid bool) ([]model.ProbeNode, error)
	ShareNodesForShare(ctx context.Context, scope tenancy.Scope, sh *model.Share) ([]model.ProbeNode, error)
	GetChain(ctx context.Context, scope tenancy.Scope, id string) (*model.Chain, error)
	ResolveToken(ctx context.Context, tokenHash string) (*model.Share, error)
	CountDistinctDevices(ctx context.Context, scope tenancy.Scope, shareID string, window time.Duration, candidate ...string) (int, error)
	CountDistinctDevicesByShare(ctx context.Context, scope tenancy.Scope, shareIDs []string, window time.Duration) (map[string]int, error)
	ListAccesses(ctx context.Context, scope tenancy.Scope, shareID string, limit int) ([]model.ShareAccess, error)
	RecordAccess(ctx context.Context, scope tenancy.Scope, shareID string, access model.ShareAccess) error
}

// TemplateSource resolves delivery templates.
type TemplateSource interface {
	GetByID(ctx context.Context, scope tenancy.Scope, id string) (model.DeliveryTemplate, error)
	Get(ctx context.Context, scope tenancy.Scope) (model.DeliveryTemplate, error)
}

// RouteRuleSource lists shared routing rules.
type RouteRuleSource interface {
	List(ctx context.Context, scope tenancy.Scope) ([]model.RouteRule, error)
}

// Deps wires the share application service to its ports.
type Deps struct {
	Shares      ShareStore
	Templates   TemplateSource
	Rules       RouteRuleSource
	Chains      chain.Resolver
	Hosts       host.Resolver
	Credentials credential.Resolver
	Logger      *slog.Logger
}

type Service struct {
	shares      ShareStore
	templates   TemplateSource
	rules       RouteRuleSource
	chains      chain.Resolver
	hosts       host.Resolver
	credentials credential.Resolver
	logger      *slog.Logger
}

// NewService builds a share service from composition-root ports.
func NewService(deps Deps) *Service {
	logger := deps.Logger
	if logger == nil {
		logger = slog.Default()
	}
	return &Service{
		shares:      deps.Shares,
		templates:   deps.Templates,
		rules:       deps.Rules,
		chains:      deps.Chains,
		hosts:       deps.Hosts,
		credentials: deps.Credentials,
		logger:      logger,
	}
}

func (s *Service) Update(ctx context.Context, scope tenancy.Scope, id string, in model.UpdateShareInput) (*model.Share, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	return s.shares.Update(ctx, scope, id, in)
}

// RotateToken generates a replacement token with this package's token codec,
// persists only its digest and prefix, and returns the plaintext exactly once.
func (s *Service) Create(ctx context.Context, scope tenancy.Scope, in model.CreateShareInput) (*model.Share, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	return s.shares.Create(ctx, scope, in)
}

func (s *Service) List(ctx context.Context, scope tenancy.Scope) ([]model.Share, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	return s.shares.List(ctx, scope)
}

func (s *Service) Get(ctx context.Context, scope tenancy.Scope, id string) (*model.Share, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	return s.shares.Get(ctx, scope, id)
}

func (s *Service) Delete(ctx context.Context, scope tenancy.Scope, id string) error {
	if err := s.ready(); err != nil {
		return err
	}
	return s.shares.Delete(ctx, scope, id)
}

func (s *Service) Revoke(ctx context.Context, scope tenancy.Scope, id string) error {
	if err := s.ready(); err != nil {
		return err
	}
	return s.shares.Revoke(ctx, scope, id)
}

func (s *Service) ResolveToken(ctx context.Context, tokenHash string) (*model.Share, error) {
	return s.shares.ResolveToken(ctx, tokenHash)
}
func (s *Service) CountDistinctDevices(ctx context.Context, scope tenancy.Scope, shareID string, window time.Duration, candidate ...string) (int, error) {
	return s.shares.CountDistinctDevices(ctx, scope, shareID, window, candidate...)
}
func (s *Service) CountDistinctDevicesByShare(ctx context.Context, scope tenancy.Scope, shareIDs []string, window time.Duration) (map[string]int, error) {
	return s.shares.CountDistinctDevicesByShare(ctx, scope, shareIDs, window)
}
func (s *Service) ListAccesses(ctx context.Context, scope tenancy.Scope, shareID string, limit int) ([]model.ShareAccess, error) {
	return s.shares.ListAccesses(ctx, scope, shareID, limit)
}
func (s *Service) RecordAccess(ctx context.Context, scope tenancy.Scope, shareID string, access model.ShareAccess) error {
	return s.shares.RecordAccess(ctx, scope, shareID, access)
}

func (s *Service) RotateToken(ctx context.Context, scope tenancy.Scope, id string) (*model.Share, string, error) {
	if err := s.ready(); err != nil {
		return nil, "", err
	}
	token, hash, prefix, err := NewToken()
	if err != nil {
		return nil, "", fmt.Errorf("share: rotate token: %w", err)
	}
	rotated, err := s.shares.RotateToken(ctx, scope, id, hash, prefix)
	if err != nil {
		return nil, "", err
	}
	return rotated, token, nil
}

func (s *Service) ready() error {
	if s == nil || s.shares == nil {
		return fmt.Errorf("share: store is not configured")
	}
	return nil
}

// NewToken returns a 256-bit URL-safe token, its SHA-256 hex digest and a short
// non-secret display prefix. Only the digest is persisted.
func NewToken() (token, hash, prefix string, err error) {
	raw := make([]byte, TokenBytes)
	if _, err := io.ReadFull(rand.Reader, raw); err != nil {
		return "", "", "", fmt.Errorf("share: generate token: %w", err)
	}
	token = base64.RawURLEncoding.EncodeToString(raw)
	hash = HashToken(token)
	prefix = token
	if len(prefix) > 8 {
		prefix = prefix[:8]
	}
	return token, hash, prefix, nil
}

// HashToken returns the lowercase hex SHA-256 digest of token.
func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// ValidToken accepts only the exact opaque format this package generates.
func ValidToken(token string) bool {
	raw, err := base64.RawURLEncoding.DecodeString(token)
	return err == nil && len(raw) == TokenBytes
}

// Render resolves a share expression to public, non-blocked nodes, decrypts
// credentials, and produces the requested document. Nodes whose envelope is
// missing, unreadable or invalid are skipped rather than leaking a broken
// entry; they are logged by id only.
func (s *Service) Render(ctx context.Context, sh *model.Share) (*Document, error) {
	if s == nil || s.shares == nil {
		return nil, fmt.Errorf("share: store is not configured")
	}
	if sh == nil {
		return nil, fmt.Errorf("share: nil share")
	}
	if s.credentials == nil {
		return nil, fmt.Errorf("share: credential resolver is not configured")
	}
	scope := tenancy.Scope{TenantID: sh.TenantID}
	probeNodes, err := s.shares.ShareNodes(ctx, scope, sh.Expression, sh.MaxNodes, sh.AllowPaid)
	if err != nil {
		return nil, err
	}
	nodes, err := s.buildRenderNodes(ctx, scope, probeNodes, sh.NameTemplate)
	if err != nil {
		return nil, err
	}
	// Host overrides are resolved for this exact share. MVP renders them only
	// into Clash YAML; sing-box/base64/links documents are unchanged.
	hosts, err := s.hosts.Effective(ctx, scope, model.HostScopeShare, sh.ID)
	if err != nil {
		return nil, fmt.Errorf("share: load hosts: %w", err)
	}
	doc, err := s.renderNodes(sh.Format, nodes, sh.MaxNodes, hosts)
	if err != nil {
		return nil, err
	}
	return s.applyShareScript(ctx, sh, doc)
}

func (s *Service) buildRenderNodes(ctx context.Context, scope tenancy.Scope, probeNodes []model.ProbeNode, nameTemplate string) ([]RenderNode, error) {
	if len(probeNodes) == 0 {
		return nil, nil
	}
	if s.credentials == nil {
		return nil, errors.New("share: credential resolver is not configured")
	}
	ids := make([]string, 0, len(probeNodes))
	for _, pn := range probeNodes {
		ids = append(ids, pn.ID)
	}
	resolution, err := s.credentials.Resolve(ctx, scope, ids)
	if err != nil {
		return nil, fmt.Errorf("share: load node credentials: %w", err)
	}

	out := make([]RenderNode, 0, len(probeNodes))
	prependByID := make(map[string]string, len(probeNodes))
	for _, pn := range probeNodes {
		creds, ok := resolution.Credentials[pn.ID]
		if !ok {
			if err := resolution.Errors[pn.ID]; err != nil {
				s.logger.Warn("share: load node credentials", "node_id", pn.ID, "error", err)
			} else {
				s.logger.Debug("share: skipping node without credentials", "node_id", pn.ID)
			}
			continue
		}
		n, err := pn.DomainNode()
		if err != nil {
			s.logger.Warn("share: build domain node", "node_id", pn.ID, "error", err)
			continue
		}
		n.Method = creds.Method
		n.UUID = creds.UUID
		n.Username = creds.Username
		n.Password = creds.Password
		n.Flow = creds.Flow
		if err := n.Validate(); err != nil {
			s.logger.Warn("share: invalid node", "node_id", pn.ID, "error", err)
			continue
		}
		if pn.PrependNodeID != "" {
			prependByID[pn.ID] = pn.PrependNodeID
		}
		out = append(out, RenderNode{
			ID:          pn.ID,
			DisplayName: applyShareNameTemplate(nameTemplate, pn),
			Node:        n,
			Tags:        append([]string(nil), pn.TagKeys...),
			Country:     strings.ToUpper(strings.TrimSpace(pn.MetricCountry)),
		})
	}
	if len(prependByID) > 0 {
		nameByID := make(map[string]string, len(out))
		for _, node := range out {
			nameByID[node.ID] = node.DisplayName
		}
		for i := range out {
			if target := prependByID[out[i].ID]; target != "" && out[i].DialerProxy == "" {
				if name, ok := nameByID[target]; ok {
					out[i].DialerProxy = name
				}
			}
		}
	}
	return out, nil
}

// RenderNodes sorts and names nodes deterministically, applies the node cap and
// renders the requested format. Ordering is display name then id; duplicate or
// reserved names receive a stable id suffix. It renders without host overrides;
// Render uses the share-scoped resolver.
func (s *Service) RenderNodes(format string, nodes []RenderNode, maxNodes int) (*Document, error) {
	return s.renderNodes(format, nodes, maxNodes, nil)
}

func (s *Service) renderNodes(format string, nodes []RenderNode, maxNodes int, hosts map[string]string) (*Document, error) {
	if !model.ValidShareFormat(format) {
		return nil, fmt.Errorf("share: unsupported format %q", format)
	}
	if maxNodes == 0 {
		maxNodes = model.DefaultShareMaxNodes
	}
	if maxNodes < 1 || maxNodes > model.MaxShareNodes {
		return nil, fmt.Errorf("share: max nodes must be between 1 and %d", model.MaxShareNodes)
	}

	ordered := make([]RenderNode, 0, len(nodes))
	for _, n := range nodes {
		if n.Node == nil {
			continue
		}
		ordered = append(ordered, n)
	}
	sort.SliceStable(ordered, func(i, j int) bool {
		left, right := ordered[i], ordered[j]
		if left.DisplayName != right.DisplayName {
			return left.DisplayName < right.DisplayName
		}
		return left.ID < right.ID
	})
	if len(ordered) > maxNodes {
		ordered = ordered[:maxNodes]
	}
	named := assignNames(ordered)

	var (
		content     []byte
		contentType string
		err         error
	)
	switch format {
	case model.ShareFormatClash, model.ShareFormatStash:
		content, contentType, err = renderClash(named, hosts)
	case model.ShareFormatSingBox:
		content, contentType, err = renderSingBox(named)
	case model.ShareFormatBase64:
		content, contentType, err = renderBase64(named)
	case model.ShareFormatLinks:
		content, contentType, err = renderLinks(named)
	case model.ShareFormatV2ray:
		content, contentType, err = renderV2ray(named)
	case model.ShareFormatSurge, model.ShareFormatSurfboard:
		content, contentType, err = renderSurgeWithTemplate(named, nil, hosts, nil, model.DefaultDeliveryTemplate(""), nil)
	case model.ShareFormatLoon:
		content, contentType, err = renderLoon(named)
	case model.ShareFormatQuantumultX:
		content, contentType, err = renderQuantumultX(named)
	case model.ShareFormatEgern:
		content, contentType, err = renderEgern(named)
	}
	if err != nil {
		return nil, err
	}
	if len(content) > MaxDocumentBytes {
		return nil, ErrDocumentTooLarge
	}
	return &Document{
		Content:     content,
		ContentType: contentType,
		ETag:        computeETag(content),
		Format:      format,
		NodeCount:   len(named),
		NodeNames:   collectNamedNodeNames(named),
	}, nil
}

func collectNamedNodeNames(named []namedNode) []string {
	if len(named) == 0 {
		return nil
	}
	out := make([]string, 0, len(named))
	for _, n := range named {
		if strings.TrimSpace(n.Name) != "" {
			out = append(out, n.Name)
		}
	}
	return out
}

type namedNode struct {
	RenderNode
	Name string
}

var reservedNames = map[string]bool{
	"proxy": true, "direct": true, "reject": true, "global": true,
	"block": true, "dns": true,
}

func assignNames(nodes []RenderNode) []namedNode {
	out := make([]namedNode, 0, len(nodes))
	chosen := make(map[string]bool, len(nodes))
	for _, n := range nodes {
		base := sanitizeName(n.DisplayName)
		if base == "" {
			base = sanitizeName(n.Node.Protocol) + "-" + shortID(n.ID)
		}
		name := base
		if reservedNames[strings.ToLower(name)] || chosen[name] {
			name = base + "-" + shortID(n.ID)
			for i := 2; chosen[name]; i++ {
				name = fmt.Sprintf("%s-%s-%d", base, shortID(n.ID), i)
			}
		}
		chosen[name] = true
		out = append(out, namedNode{RenderNode: n, Name: name})
	}
	return out
}

func sanitizeName(name string) string {
	name = strings.NewReplacer("\n", " ", "\r", " ", "\t", " ").Replace(name)
	return strings.TrimSpace(name)
}

func shortID(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

func computeETag(content []byte) string {
	sum := sha256.Sum256(content)
	return `"` + hex.EncodeToString(sum[:]) + `"`
}

func renderClash(nodes []namedNode, hosts map[string]string) ([]byte, string, error) {
	proxies := make([]map[string]any, 0, len(nodes))
	names := make([]string, 0, len(nodes))
	for _, n := range nodes {
		proxy, err := protocol.RenderClashProxy(n.Node, n.Name)
		if err != nil {
			return nil, "", fmt.Errorf("share: render clash proxy: %w", err)
		}
		proxies = append(proxies, proxy)
		names = append(names, n.Name)
	}
	groupMembers := names
	if len(groupMembers) == 0 {
		// A selector must reference at least one proxy; keep an empty share
		// parseable by falling back to the built-in DIRECT outbound.
		groupMembers = []string{"DIRECT"}
	}
	doc := map[string]any{
		"mixed-port": 7890,
		"allow-lan":  false,
		"mode":       "rule",
		"log-level":  "warning",
		"proxies":    proxies,
		"proxy-groups": []map[string]any{{
			"name":    "PROXY",
			"type":    "select",
			"proxies": groupMembers,
		}},
		"rules": []string{"MATCH,PROXY"},
	}
	if len(hosts) > 0 {
		// Copy so a caller cannot mutate the map after rendering; yaml.v3 sorts
		// map keys, keeping the document and ETag stable.
		normalized := make(map[string]string, len(hosts))
		for name, ip := range hosts {
			normalized[name] = ip
		}
		doc["hosts"] = normalized
	}
	content, err := yaml.Marshal(doc)
	if err != nil {
		return nil, "", fmt.Errorf("share: marshal clash yaml: %w", err)
	}
	return content, clashContentType, nil
}

func renderSingBox(nodes []namedNode) ([]byte, string, error) {
	outbounds := make([]map[string]any, 0, len(nodes)+2)
	tags := make([]string, 0, len(nodes))
	for _, n := range nodes {
		out, err := protocol.RenderSingBoxOutbound(n.Node, n.Name)
		if err != nil {
			return nil, "", fmt.Errorf("share: render sing-box outbound: %w", err)
		}
		outbounds = append(outbounds, out)
		tags = append(tags, n.Name)
	}
	selectorTargets := tags
	if len(selectorTargets) == 0 {
		selectorTargets = []string{"direct"}
	}
	selector := map[string]any{
		"type":      "selector",
		"tag":       "PROXY",
		"outbounds": selectorTargets,
	}
	if len(selectorTargets) > 0 {
		selector["default"] = selectorTargets[0]
	}
	outbounds = append(outbounds,
		selector,
		map[string]any{"type": "direct", "tag": "direct"},
	)
	doc := map[string]any{
		"log":       map[string]any{"level": "warn"},
		"outbounds": outbounds,
		"route":     map[string]any{"final": "PROXY"},
	}
	content, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return nil, "", fmt.Errorf("share: marshal sing-box json: %w", err)
	}
	return content, singboxContentType, nil
}

func renderBase64(nodes []namedNode) ([]byte, string, error) {
	lines, err := renderLinkLines(nodes)
	if err != nil {
		return nil, "", err
	}
	encoded := base64.StdEncoding.EncodeToString([]byte(strings.Join(lines, "\n")))
	return []byte(encoded), textContentType, nil
}

// renderV2ray emits the widely-supported v2ray subscription dialect: a
// standard base64 document whose decoded body is one canonical share link per
// line. Link serialization is delegated to the protocol codec, so v2ray stays
// byte-identical to the links/base64 exports for the same nodes.
func renderV2ray(nodes []namedNode) ([]byte, string, error) {
	lines, err := renderLinkLines(nodes)
	if err != nil {
		return nil, "", err
	}
	body := strings.Join(lines, "\n")
	if body != "" {
		body += "\n"
	}
	encoded := base64.StdEncoding.EncodeToString([]byte(body))
	return []byte(encoded), textContentType, nil
}

func renderLinks(nodes []namedNode) ([]byte, string, error) {
	lines, err := renderLinkLines(nodes)
	if err != nil {
		return nil, "", err
	}
	content := strings.Join(lines, "\n")
	if content != "" {
		content += "\n"
	}
	return []byte(content), textContentType, nil
}

func renderLinkLines(nodes []namedNode) ([]string, error) {
	lines := make([]string, 0, len(nodes))
	for _, n := range nodes {
		link, err := protocol.Render(n.Node)
		if err != nil {
			return nil, fmt.Errorf("share: render link: %w", err)
		}
		lines = append(lines, link)
	}
	return lines, nil
}
