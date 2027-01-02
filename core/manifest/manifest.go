package manifest

import "github.com/thedavidweng/tg-drive/core/telegram"

const (
	DefaultCaptionBudget = 1024
	DefaultTextBudget    = 4096
	DefaultMargin        = 16
	DefaultZone1Budget   = 256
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

// CaptionDetails carries optional human-facing presentation metadata for the
// two-zone collapsed-blockquote caption renderer (ADR 0063).
type CaptionDetails struct {
	Title          string
	Qualifiers     []string
	Specs          []string
	SidecarSummary string
	RestoreHint    string
	PartCount      int
}

// Empty reports whether no rich two-zone details are set.
func (d CaptionDetails) Empty() bool {
	return d.Title == "" && len(d.Qualifiers) == 0 && len(d.Specs) == 0 &&
		d.SidecarSummary == "" && d.RestoreHint == "" && d.PartCount <= 1
}

// CaptionResult holds the rendered caption and its UTF-16 message entities.
type CaptionResult struct {
	Caption      string
	Entities     []telegram.MessageEntity
	Visible      string
	Collapsed    string
	UTF16Units   int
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
