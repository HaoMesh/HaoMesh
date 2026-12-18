package model

const (
	SourceCategoryPublicFree   = "public_free"
	SourceCategoryWild         = "wild"
	SourceCategoryTransparent  = "transparent"
	SourceCategoryUnclassified = "unclassified"
)

// ValidSourceCategory reports whether value is one of the five categories.
func ValidSourceCategory(value string) bool {
	switch value {
	case SourceCategoryPaidSubscription, SourceCategoryPublicFree,
		SourceCategoryWild, SourceCategoryTransparent, SourceCategoryUnclassified:
		return true
	default:
		return false
	}
}
