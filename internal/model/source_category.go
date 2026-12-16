package model

const (
	SourceCategoryPublicFree   = "public_free"
	SourceCategoryWild         = "wild"
	SourceCategoryUnclassified = "unclassified"
)

// ValidSourceCategory reports whether value is one of the four categories.
func ValidSourceCategory(value string) bool {
	switch value {
	case SourceCategoryPaidSubscription, SourceCategoryPublicFree,
		SourceCategoryWild, SourceCategoryUnclassified:
		return true
	default:
		return false
	}
}
