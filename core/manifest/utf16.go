package manifest

import "unicode/utf8"

// UTF16Units counts UTF-16 code units per Telegram rules.
func UTF16Units(s string) int {
	ascii := true
	for i := 0; i < len(s); i++ {
		if s[i] >= utf8.RuneSelf {
			ascii = false
			break
		}
	}
	if ascii {
		return len(s)
	}
	units := 0
	for i := 0; i < len(s); {
		if s[i] < utf8.RuneSelf {
			units++
			i++
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		if r >= 0x10000 {
			units += 2
		} else {
			units++
		}
		i += size
	}
	return units
}

func fitsUTF16(s string, budget, margin, defaultBudget int) bool {
	if budget <= 0 {
		budget = defaultBudget
	}
	if margin <= 0 {
		margin = DefaultMargin
	}
	return UTF16Units(s) <= budget-margin
}

// FitsTelegramCaption reports whether s fits the safe caption budget.
func FitsTelegramCaption(s string, budget, margin int) bool {
	return fitsUTF16(s, budget, margin, DefaultCaptionBudget)
}

// FitsTelegramText reports whether s fits the safe text budget.
func FitsTelegramText(s string, budget, margin int) bool {
	return fitsUTF16(s, budget, margin, DefaultTextBudget)
}

// TruncateUTF16 cuts s to at most limit UTF-16 code units, on a rune
// boundary, marking a cut with an ellipsis. It returns "" when not even the
// ellipsis fits, so callers can tell "shortened" from "no room at all".
func TruncateUTF16(s string, limit int) string {
	if limit <= 0 {
		return ""
	}
	const ellipsis = "…"
	room := limit - 1
	total, used, cut := 0, 0, 0
	overflow := false
	for i := 0; i < len(s); {
		var r rune
		var size int
		if s[i] < utf8.RuneSelf {
			r, size = rune(s[i]), 1
		} else {
			r, size = utf8.DecodeRuneInString(s[i:])
		}
		n := 1
		if r >= 0x10000 {
			n = 2
		}
		total += n
		if !overflow && used+n <= room {
			used += n
			cut = i + size
		} else {
			overflow = true
		}
		i += size
	}
	if total <= limit {
		return s
	}
	if room <= 0 || cut == 0 {
		return ""
	}
	return s[:cut] + ellipsis
}
