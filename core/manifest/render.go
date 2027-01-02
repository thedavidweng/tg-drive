package manifest

import (
	"encoding/base64"
	"fmt"
	"strings"

	apperr "github.com/thedavidweng/tg-drive/core/errors"
	"github.com/thedavidweng/tg-drive/core/fsmodel"
	"github.com/thedavidweng/tg-drive/core/telegram"
)

func b64(s string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(s))
}

func dashOr(v string) string {
	if v == "" {
		return "-"
	}
	return v
}

// RenderCompact renders td:v1 compact metadata line.
func RenderCompact(m FileMeta) string {
	return fmt.Sprintf("td:v1 p=%s n=%s s=%d h=%s m=%s",
		b64(m.CanonicalPath), b64(m.DisplayName), m.Size, dashOr(m.Hash), dashOr(m.MIME))
}

// RenderManifestReply renders td-manifest:v1 full text.
func RenderManifestReply(m FileMeta) string {
	parent := fsmodel.ParentPath(m.CanonicalPath)
	if parent == "" {
		parent = "/"
	}
	lines := []string{
		"td-manifest:v1",
		fmt.Sprintf("p=%s", b64(m.CanonicalPath)),
		fmt.Sprintf("n=%s", b64(m.DisplayName)),
		fmt.Sprintf("parent=%s", b64(parent)),
		fmt.Sprintf("size=%d", m.Size),
		fmt.Sprintf("hash=%s", dashOr(m.Hash)),
		fmt.Sprintf("mime=%s", dashOr(m.MIME)),
	}
	if m.Created != "" {
		lines = append(lines, fmt.Sprintf("created=%s", m.Created))
	}
	if len(m.Tags) > 0 {
		lines = append(lines, fmt.Sprintf("tags=%s", strings.Join(m.Tags, " ")))
	}
	return strings.Join(lines, "\n")
}

// RenderManifestReplyFitting keeps required metadata and as many shallow
// tags as fit in the text-message budget. Deep tags are dropped first.
func RenderManifestReplyFitting(m FileMeta, budget, margin int) string {
	if budget <= 0 {
		budget = DefaultTextBudget
	}
	if margin <= 0 {
		margin = DefaultMargin
	}
	limit := budget - margin
	tags := append([]string(nil), m.Tags...)
	for {
		candidate := m
		candidate.Tags = tags
		reply := RenderManifestReply(candidate)
		if UTF16Units(reply) <= limit || len(tags) == 0 {
			return reply
		}
		tags = tags[:len(tags)-1]
	}
}

// RenderCaption builds the human media caption. Machine metadata and
// path-derived browsing scaffolding never ride on modern captions; they live
// in the discussion-thread manifest (ADR 0018).
func RenderCaption(m FileMeta, budget, margin int) (CaptionResult, error) {
	return RenderCaptionWithPrefix(m, "", budget, margin)
}

// RenderCaptionWithPrefix renders the caption with an imported message's own
// text above the display name, separated by a blank line. Imports need it:
// the source caption is content in its own right and must stay visible on the
// republished message. A prefix too long for the budget is truncated rather
// than dropped, and never displaces the display name.
func RenderCaptionWithPrefix(m FileMeta, prefix string, budget, margin int) (CaptionResult, error) {
	if budget <= 0 {
		budget = DefaultCaptionBudget
	}
	if margin <= 0 {
		margin = DefaultMargin
	}
	limit := budget - margin

	block := []string{m.DisplayName}

	var lines []string
	if prefix = strings.TrimRight(prefix, "\n"); prefix != "" {
		// +2 for the blank line that separates the prefix from the block.
		room := limit - UTF16Units(strings.Join(block, "\n")) - 2
		prefix = TruncateUTF16(prefix, room)
		if prefix != "" {
			lines = append(lines, prefix, "")
		}
	}
	lines = append(lines, block...)
	caption := strings.TrimRight(strings.Join(lines, "\n"), "\n")
	if !FitsTelegramCaption(caption, budget, margin) {
		return CaptionResult{}, apperr.New(apperr.ErrCaptionTooLong, "caption exceeds minimum budget")
	}
	return CaptionResult{
		Caption:    caption,
		Visible:    caption,
		UTF16Units: UTF16Units(caption),
	}, nil
}

// RenderRichCaption renders a two-zone human caption within B = budget - margin
// UTF-16 code units: Zone 1 visible header (<= DefaultZone1Budget) plus an
// optional Zone 2 collapsed blockquote carrying technical specs and hints.
// Internal remote paths and #td_* tags are never emitted (ADR 0063).
func RenderRichCaption(m FileMeta, prefix string, details CaptionDetails, budget, margin int) (CaptionResult, error) {
	if details.Empty() {
		return RenderCaptionWithPrefix(m, prefix, budget, margin)
	}
	if budget <= 0 {
		budget = DefaultCaptionBudget
	}
	if margin <= 0 {
		margin = DefaultMargin
	}
	limit := budget - margin
	if limit <= 0 {
		return CaptionResult{}, apperr.New(apperr.ErrCaptionTooLong, "caption exceeds minimum budget")
	}

	title := strings.TrimSpace(details.Title)
	if title == "" {
		title = m.DisplayName
	}
	var badges []string
	for _, q := range details.Qualifiers {
		if q = strings.TrimSpace(q); q != "" {
			badges = append(badges, "["+q+"]")
		}
	}
	if details.PartCount > 1 {
		badges = append(badges, fmt.Sprintf("[%d parts]", details.PartCount))
	}

	zone1Limit := min(DefaultZone1Budget, limit)
	header := title
	if len(badges) > 0 {
		suffix := " " + strings.Join(badges, " ")
		if UTF16Units(title)+UTF16Units(suffix) <= zone1Limit {
			header = title + suffix
		} else if room := zone1Limit - UTF16Units(suffix); room > 1 {
			if cut := TruncateUTF16(title, room); cut != "" {
				header = cut + suffix
			} else {
				header = TruncateUTF16(title+suffix, zone1Limit)
			}
		} else {
			header = TruncateUTF16(title+suffix, zone1Limit)
		}
	} else {
		header = TruncateUTF16(header, zone1Limit)
	}

	visible := header
	if prefix = strings.TrimRight(prefix, "\n"); prefix != "" {
		room := limit - UTF16Units(header) - 2
		if prefix = TruncateUTF16(prefix, room); prefix != "" {
			visible = prefix + "\n\n" + header
		}
	}
	if UTF16Units(visible) > limit {
		visible = TruncateUTF16(visible, limit)
	}
	if visible == "" {
		return CaptionResult{}, apperr.New(apperr.ErrCaptionTooLong, "caption exceeds minimum budget")
	}

	var zone2Lines []string
	for _, s := range details.Specs {
		if s = strings.TrimSpace(s); s != "" {
			zone2Lines = append(zone2Lines, s)
		}
	}
	if s := strings.TrimSpace(details.SidecarSummary); s != "" {
		zone2Lines = append(zone2Lines, s)
	}
	if s := strings.TrimSpace(details.RestoreHint); s != "" {
		zone2Lines = append(zone2Lines, s)
	}

	caption := visible
	collapsed := ""
	var entities []telegram.MessageEntity
	if len(zone2Lines) > 0 {
		rem := limit - UTF16Units(visible) - 2
		if cut := TruncateUTF16(strings.Join(zone2Lines, "\n"), rem); cut != "" {
			collapsed = cut
			offset := UTF16Units(visible) + 2
			length := UTF16Units(collapsed)
			caption = visible + "\n\n" + collapsed
			entities = []telegram.MessageEntity{{
				Type:      telegram.EntityBlockquote,
				Offset:    offset,
				Length:    length,
				Collapsed: true,
			}}
		}
	}

	return CaptionResult{
		Caption:    caption,
		Entities:   entities,
		Visible:    visible,
		Collapsed:  collapsed,
		UTF16Units: UTF16Units(caption),
	}, nil
}

// RenderLegacyCaption renders the pre-ADR-0018 caption: human text plus the
// td:v1 compact machine line, falling back to a minimal caption plus a full
// td-manifest:v1 reply text when the record does not fit. It exists only so
// rows published with the legacy in-channel carriers can be edited (mv,
// repair) without losing their machine record; new uploads never use it.
func RenderLegacyCaption(m FileMeta, budget, margin int) (caption, manifestReply string, needsReply bool, err error) {
	if budget <= 0 {
		budget = DefaultCaptionBudget
	}
	if margin <= 0 {
		margin = DefaultMargin
	}
	limit := budget - margin

	lines := []string{m.DisplayName}
	if m.ParentHuman != "" {
		lines = append(lines, m.ParentHuman+"/")
	} else {
		lines = append(lines, "")
	}
	compact := RenderCompact(m)
	lines = append(lines, "", compact, "")

	// UTF-16 length is additive over concatenation, so the running count
	// tracks each appended tag instead of re-encoding the whole caption.
	cur := UTF16Units(strings.Join(lines, "\n"))
	var included []string
	for _, tag := range m.Tags {
		add := UTF16Units("\n" + tag)
		if cur+add > limit {
			break
		}
		lines = append(lines, tag)
		included = append(included, tag)
		cur += add
	}
	caption = strings.TrimRight(strings.Join(lines, "\n"), "\n")
	allTagsIncluded := len(included) == len(m.Tags)
	if FitsTelegramCaption(caption, budget, margin) && allTagsIncluded {
		return caption, "", false, nil
	}

	// Manifest reply fallback
	minLines := []string{m.DisplayName, m.ParentHuman + "/", "", "td:v1 manifest=reply", ""}
	minCur := UTF16Units(strings.Join(minLines, "\n"))
	for _, tag := range m.Tags {
		add := UTF16Units("\n" + tag)
		if minCur+add > limit {
			break
		}
		minLines = append(minLines, tag)
		minCur += add
	}
	minCaption := strings.TrimRight(strings.Join(minLines, "\n"), "\n")
	if !FitsTelegramCaption(minCaption, budget, margin) {
		return "", "", false, apperr.New(apperr.ErrCaptionTooLong, "caption exceeds minimum budget")
	}
	return minCaption, RenderManifestReplyFitting(m, DefaultTextBudget, margin), true, nil
}

// RenderTombstoneCaption renders the redacted media caption for a deleted file.
func RenderTombstoneCaption(displayName, canonicalPath string) string {
	return fmt.Sprintf("%s\n\ntd:v1 deleted=true p=%s", displayName, b64(canonicalPath))
}

// RenderTombstoneManifest renders the redacted manifest reply for a deleted file.
func RenderTombstoneManifest(canonicalPath string) string {
	return fmt.Sprintf("td-manifest:v1\ndeleted=true\np=%s", b64(canonicalPath))
}
