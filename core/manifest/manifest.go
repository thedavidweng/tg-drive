package manifest

const (
	DefaultCaptionBudget = 1024
	DefaultTextBudget    = 4096
	DefaultMargin        = 16
)

// FileMeta holds metadata for caption/manifest rendering.
type FileMeta struct {
	CanonicalPath string
	DisplayName   string
	ParentHuman   string
	Size          int64
	Hash          string
	MIME          string
	Created       string
	Tags          []string
}

// CaptionResult holds the rendered caption. Modern captions no longer carry
// path-derived tags, so IncludedTags is empty for RenderCaption and
// RenderCaptionWithPrefix; it remains for compatibility with callers that
// inspect the result.
type CaptionResult struct {
	Caption      string
	IncludedTags []string
}

// ParsedMeta is parsed td metadata.
type ParsedMeta struct {
	CanonicalPath string
	DisplayName   string
	Size          int64
	Hash          string
	MIME          string
	Parent        string
	Created       string
	Tags          []string
	ManifestReply bool
	Deleted       bool
}
