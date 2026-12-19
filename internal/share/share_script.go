package share

import (
	"context"
	"fmt"
	"strings"

	"haomesh/internal/model"
	"haomesh/internal/scripting"
)

// applyShareScript runs the optional per-share Goja post-processing script
// over the rendered document. The script cannot see credentials except what
// the rendered document already contains (which is the subscription body).
func (s *Service) applyShareScript(ctx context.Context, sh *model.Share, doc *Document) (*Document, error) {
	if sh == nil || strings.TrimSpace(sh.NodeScript) == "" || doc == nil {
		return doc, nil
	}
	result, err := scripting.Run(ctx, sh.NodeScript, string(doc.Content))
	if err != nil {
		return nil, fmt.Errorf("share: node script: %w", err)
	}
	if len(result.Content) > MaxDocumentBytes {
		return nil, ErrDocumentTooLarge
	}
	doc.Content = []byte(result.Content)
	doc.ETag = computeETag(doc.Content)
	// When the script reports the surviving nodes, keep the counters and the
	// snapshot diff aligned with the rewritten document. Without a report the
	// node set is assumed unchanged (content-only rewriting).
	if result.Nodes != nil {
		doc.NodeNames = result.Nodes
		doc.NodeCount = len(result.Nodes)
	}
	return doc, nil
}
