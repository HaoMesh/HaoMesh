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
	out, err := scripting.RunPostScript(ctx, sh.NodeScript, string(doc.Content))
	if err != nil {
		return nil, fmt.Errorf("share: node script: %w", err)
	}
	if len(out) > MaxDocumentBytes {
		return nil, ErrDocumentTooLarge
	}
	doc.Content = []byte(out)
	doc.ETag = computeETag(doc.Content)
	return doc, nil
}
