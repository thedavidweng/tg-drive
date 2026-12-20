package manifest

import "strings"

// SplitHumanAndMachine returns the human-visible prefix before any td:v1 /
// td-manifest / td-album line. Used when adopting a message that already has a caption.
func SplitHumanAndMachine(s string) string {
	if s == "" {
		return ""
	}
	for start := 0; start < len(s); {
		end := strings.IndexByte(s[start:], '\n')
		lineEnd := len(s)
		if end >= 0 {
			lineEnd = start + end
		}
		if lineHasMachineMeta(s[start:lineEnd]) {
			return strings.TrimRight(s[:start], "\n")
		}
		if end < 0 {
			break
		}
		start = lineEnd + 1
	}
	return strings.TrimRight(s, "\n")
}

// lineHasMachineMeta reports whether one trimmed line is a machine metadata
// record: a line that STARTS with the td:v1 / td-manifest:v1 / td-album:v1 /
// td-origin:v1 / td-dupe:v1 marker. Line-anchoring matters: a human caption
// that merely mentions "td:v1" mid-sentence must not be treated as managed
// metadata.
func lineHasMachineMeta(line string) bool {
	t := strings.TrimSpace(line)
	return strings.HasPrefix(t, "td:v1") ||
		strings.HasPrefix(t, "td-manifest:v1") ||
		strings.HasPrefix(t, AlbumMagic) ||
		strings.HasPrefix(t, OriginMagic) ||
		strings.HasPrefix(t, DupeMagic)
}

// HasMachineMeta reports whether s contains a machine metadata line.
func HasMachineMeta(s string) bool {
	for start := 0; start < len(s); {
		end := strings.IndexByte(s[start:], '\n')
		if end < 0 {
			return lineHasMachineMeta(s[start:])
		}
		if lineHasMachineMeta(s[start : start+end]) {
			return true
		}
		start += end + 1
	}
	return false
}

// StripAdoptScaffold removes the filename + parent/ lines import used to
// inject above td:v1, leaving only the original human caption.
func StripAdoptScaffold(human, display, parentHuman string) string {
	human = strings.TrimRight(human, "\n")
	if display == "" {
		return human
	}
	if parentHuman != "" {
		scaffold := display + "\n" + parentHuman + "/"
		if human == scaffold {
			return ""
		}
		for _, sep := range []string{"\n\n" + scaffold, "\n" + scaffold} {
			if before, ok := strings.CutSuffix(human, sep); ok {
				return strings.TrimRight(before, "\n")
			}
		}
	}
	return human
}

// StripRenderedScaffold removes the legacy modern-caption path scaffolding
// from a caption while preserving any imported or user-authored prefix.
// Only an exact suffix made from the indexed display name, parent line, and
// stored path-tag prefix is removed. This keeps human hashtags and text that
// merely resemble the scaffold intact.
func StripRenderedScaffold(caption, display, parentHuman string, tags []string) (string, bool) {
	caption = strings.TrimRight(caption, "\n")
	if caption == "" || display == "" {
		return caption, false
	}

	for count := len(tags); count >= 0; count-- {
		lines := []string{display}
		if parentHuman != "" {
			lines = append(lines, parentHuman+"/")
		} else {
			lines = append(lines, "")
		}
		if count > 0 {
			lines = append(lines, "")
			lines = append(lines, tags[:count]...)
		}
		suffix := strings.Join(lines, "\n")
		if caption == suffix {
			clean := display
			return clean, clean != caption
		}
		separator := "\n\n" + suffix
		if before, ok := strings.CutSuffix(caption, separator); ok {
			prefix := strings.TrimRight(before, "\n")
			if prefix != "" {
				return prefix, true
			}
			return display, true
		}
	}
	return caption, false
}

// HumanVisibleCaption is what should remain on the Telegram media/text
// message: the original human caption, or the filename if there was none.
func HumanVisibleCaption(body, display, parentHuman string) string {
	human := StripAdoptScaffold(SplitHumanAndMachine(body), display, parentHuman)
	if strings.TrimSpace(human) != "" {
		return human
	}
	return display
}
