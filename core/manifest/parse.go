package manifest

import (
	"encoding/base64"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	apperr "github.com/thedavidweng/tg-drive/core/errors"
)

func decodeB64(s string) (string, error) {
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func isRegexSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\f' || c == '\r'
}

func isKVKeyByte(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_'
}

func compactPayload(line string) (string, bool) {
	for offset := 0; offset <= len(line)-5; {
		idx := strings.Index(line[offset:], "td:v1")
		if idx < 0 {
			return "", false
		}
		pos := offset + idx + len("td:v1")
		if pos < len(line) && isRegexSpace(line[pos]) {
			start := pos
			for start < len(line) && isRegexSpace(line[start]) {
				start++
			}
			end := start
			for end < len(line) && line[end] != '\n' {
				end++
			}
			return line[start:end], true
		}
		offset += idx + 1
	}
	return "", false
}

type compactFields struct {
	p, n, s, h, m, deleted       string
	hasP, hasN, hasS, hasH, hasM bool
}

func parseCompactKVs(s string) compactFields {
	var out compactFields
	for i := 0; i < len(s); {
		if !isKVKeyByte(s[i]) {
			i++
			continue
		}
		keyStart := i
		for i < len(s) && isKVKeyByte(s[i]) {
			i++
		}
		if i >= len(s) || s[i] != '=' {
			continue
		}
		valueStart := i + 1
		if valueStart >= len(s) || isRegexSpace(s[valueStart]) {
			continue
		}
		valueEnd := valueStart
		for valueEnd < len(s) && !isRegexSpace(s[valueEnd]) {
			valueEnd++
		}
		key, value := s[keyStart:i], s[valueStart:valueEnd]
		switch key {
		case "p":
			out.p, out.hasP = value, true
		case "n":
			out.n, out.hasN = value, true
		case "s":
			out.s, out.hasS = value, true
		case "h":
			out.h, out.hasH = value, true
		case "m":
			out.m, out.hasM = value, true
		case "deleted":
			out.deleted = value
		}
		i = valueEnd
	}
	return out
}

func parseInt64Value(s string) int64 {
	i := 0
	for i < len(s) {
		r, size := utf8.DecodeRuneInString(s[i:])
		if !unicode.IsSpace(r) {
			break
		}
		i += size
	}
	start := i
	if i < len(s) && (s[i] == '+' || s[i] == '-') {
		i++
	}
	digits := i
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	if i == digits {
		return 0
	}
	v, err := strconv.ParseInt(s[start:i], 10, 64)
	if err != nil {
		return 0
	}
	return v
}

// ParseCompact parses td:v1 compact metadata.
func ParseCompact(line string) (ParsedMeta, error) {
	payload, ok := compactPayload(line)
	if !ok {
		return ParsedMeta{}, apperr.New(apperr.ErrManifestInvalid, "missing td:v1")
	}
	if strings.Contains(payload, "manifest=reply") {
		return ParsedMeta{ManifestReply: true}, nil
	}
	kvs := parseCompactKVs(payload)
	if kvs.deleted == "true" {
		meta := ParsedMeta{Deleted: true}
		if kvs.hasP {
			meta.CanonicalPath, _ = decodeB64(kvs.p)
		}
		return meta, nil
	}
	if !kvs.hasP || !kvs.hasN {
		return ParsedMeta{}, apperr.New(apperr.ErrManifestInvalid, "missing p or n")
	}
	cp, err := decodeB64(kvs.p)
	if err != nil {
		return ParsedMeta{}, apperr.New(apperr.ErrManifestInvalid, "invalid p")
	}
	dn, err := decodeB64(kvs.n)
	if err != nil {
		return ParsedMeta{}, apperr.New(apperr.ErrManifestInvalid, "invalid n")
	}
	meta := ParsedMeta{CanonicalPath: cp, DisplayName: dn}
	if kvs.hasS {
		meta.Size = parseInt64Value(kvs.s)
	}
	if kvs.hasH && kvs.h != "-" {
		meta.Hash = kvs.h
	}
	if kvs.hasM && kvs.m != "-" {
		meta.MIME = kvs.m
	}
	return meta, nil
}

// ParseManifestReply parses td-manifest:v1 text.
func ParseManifestReply(text string) (ParsedMeta, error) {
	if !strings.HasPrefix(text, "td-manifest:v1") {
		return ParsedMeta{}, apperr.New(apperr.ErrManifestInvalid, "missing td-manifest:v1")
	}
	kvs := map[string]string{}
	for start := 0; start <= len(text); {
		end := strings.IndexByte(text[start:], '\n')
		var line string
		if end < 0 {
			line = text[start:]
			start = len(text) + 1
		} else {
			line = text[start : start+end]
			start += end + 1
		}
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "td-manifest:") {
			continue
		}
		if i := strings.IndexByte(line, '='); i > 0 {
			kvs[line[:i]] = line[i+1:]
		}
		if start > len(text) {
			break
		}
	}
	if kvs["deleted"] == "true" {
		meta := ParsedMeta{Deleted: true}
		if p, ok := kvs["p"]; ok {
			meta.CanonicalPath, _ = decodeB64(p)
		}
		return meta, nil
	}
	p, okP := kvs["p"]
	n, okN := kvs["n"]
	if !okP || !okN {
		return ParsedMeta{}, apperr.New(apperr.ErrManifestInvalid, "missing p or n")
	}
	cp, err := decodeB64(p)
	if err != nil {
		return ParsedMeta{}, apperr.New(apperr.ErrManifestInvalid, "invalid p")
	}
	dn, err := decodeB64(n)
	if err != nil {
		return ParsedMeta{}, apperr.New(apperr.ErrManifestInvalid, "invalid n")
	}
	meta := ParsedMeta{CanonicalPath: cp, DisplayName: dn}
	if v, ok := kvs["size"]; ok {
		meta.Size = parseInt64Value(v)
	}
	if v, ok := kvs["hash"]; ok && v != "-" {
		meta.Hash = v
	}
	if v, ok := kvs["mime"]; ok && v != "-" {
		meta.MIME = v
	}
	if v, ok := kvs["parent"]; ok {
		meta.Parent, _ = decodeB64(v)
	}
	if v, ok := kvs["created"]; ok {
		meta.Created = v
	}
	if v, ok := kvs["tags"]; ok {
		meta.Tags = strings.Fields(v)
	}
	return meta, nil
}

// ParseCaption extracts td:v1 from a full caption.
func ParseCaption(caption string) (ParsedMeta, error) {
	for start := 0; start < len(caption); {
		end := strings.IndexByte(caption[start:], '\n')
		var line string
		if end < 0 {
			line = caption[start:]
			start = len(caption)
		} else {
			line = caption[start : start+end]
			start += end + 1
		}
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "td:v1") {
			return ParseCompact(line)
		}
	}
	return ParsedMeta{}, apperr.New(apperr.ErrManifestInvalid, "no td:v1 in caption")
}
