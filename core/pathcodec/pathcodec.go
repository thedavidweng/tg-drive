package pathcodec

import (
	"encoding/base32"
	"fmt"
	"regexp"
	"strings"
	"unicode"

	"github.com/mozillazg/go-pinyin"
	"github.com/mozillazg/go-unidecode"
	apperr "github.com/thedavidweng/tg-drive/core/errors"
	"golang.org/x/text/unicode/norm"
	"lukechampine.com/blake3"
)

var nonAlnum = regexp.MustCompile(`[^A-Za-z0-9]+`)

// SegmentSlug generates a slug for one path segment.
func SegmentSlug(segment string, hashLen int) string {
	if hashLen <= 0 {
		hashLen = 5
	}
	seg := norm.NFC.String(segment)
	transliterated := transliterate(seg)
	slug := nonAlnum.ReplaceAllString(transliterated, "_")
	slug = strings.Trim(slug, "_")
	if slug == "" {
		slug = "x"
	}
	if len(slug) > 24 {
		slug = slug[:24]
	}
	hash := blake3.Sum256([]byte(segment))
	enc := base32.StdEncoding.WithPadding(base32.NoPadding)
	suffix := strings.ToLower(enc.EncodeToString(hash[:])[:hashLen])
	return slug + "_" + suffix
}

var defaultPinyinArgs = pinyin.NewArgs()

func transliterate(s string) string {
	if hasChinese(s) {
		py := pinyin.Pinyin(s, defaultPinyinArgs)
		var parts []string
		for _, p := range py {
			if len(p) > 0 {
				parts = append(parts, p[0])
			}
		}
		return strings.Join(parts, "")
	}
	return unidecode.Unidecode(s)
}

func hasChinese(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			return true
		}
	}
	return false
}

// SlugMapping stores segment slug info.
type SlugMapping struct {
	ParentCanonical string
	Segment         string
	Slug            string
	HashLen         int
}

// SlugKey builds the lookup key used by GenerateChain's existing map.
func SlugKey(parentCanonical, segment string) string {
	return parentCanonical + "|" + segment
}

// SlugIndex indexes slug assignments by (parent, segment) key and by parent
// for O(1) collision checks, replacing repeated scans of the flat map.
type SlugIndex struct {
	byKey         map[string]string
	takenByParent map[string]map[string]bool
}

// NewSlugIndex builds a SlugIndex from a flat SlugKey -> slug map preloaded
// from path_segment_slugs. The taken sets are filled lazily per parent:
// keys cannot be split unambiguously when a parent path itself contains
// "|", so the first lookup of a parent scans the map with the same prefix
// rule slugsInParent used and caches the result.
func NewSlugIndex(existing map[string]string) *SlugIndex {
	idx := &SlugIndex{byKey: existing, takenByParent: map[string]map[string]bool{}}
	if idx.byKey == nil {
		idx.byKey = map[string]string{}
	}
	return idx
}

// Get returns the slug assigned to segment under parent.
func (idx *SlugIndex) Get(parent, segment string) (string, bool) {
	slug, ok := idx.byKey[SlugKey(parent, segment)]
	return slug, ok
}

// Taken reports whether slug is already assigned to any segment of parent.
func (idx *SlugIndex) Taken(parent, slug string) bool {
	return idx.ensure(parent)[slug]
}

func (idx *SlugIndex) ensure(parent string) map[string]bool {
	taken, ok := idx.takenByParent[parent]
	if !ok {
		taken = map[string]bool{}
		prefix := parent + "|"
		for k, v := range idx.byKey {
			if strings.HasPrefix(k, prefix) {
				taken[v] = true
			}
		}
		idx.takenByParent[parent] = taken
	}
	return taken
}

// Put records the assignment of slug to segment under parent.
func (idx *SlugIndex) Put(parent, segment, slug string) {
	idx.byKey[SlugKey(parent, segment)] = slug
	idx.markTaken(parent, slug)
}

// markTaken records slug under parent. Because the flat key format is
// ambiguous when a parent path contains "|" (a key of parent "/a|b" also
// carries the prefix of parent "/a"), every cached parent whose prefix the
// new key matches is updated, not only the exact one.
func (idx *SlugIndex) markTaken(parent, slug string) {
	idx.ensure(parent)[slug] = true
	key := SlugKey(parent, "")
	for p, taken := range idx.takenByParent {
		if p != parent && strings.HasPrefix(key, p+"|") {
			taken[slug] = true
		}
	}
}

// Map returns the flat SlugKey -> slug map backing the index.
func (idx *SlugIndex) Map() map[string]string {
	return idx.byKey
}

// GenerateChain builds the shallow-to-deep hashtag chain for a canonical path.
// existing maps SlugKey(parent, segment) -> slug, preloaded from
// path_segment_slugs. Tag N is "#td_" + the first N segment slugs joined by
// "_", so every generated tag stays within the Telegram-safe charset.
func GenerateChain(canonical string, existing map[string]string) ([]string, []SlugMapping, error) {
	return GenerateChainIndex(canonical, NewSlugIndex(existing))
}

// GenerateChainIndex is GenerateChain driven by a SlugIndex, so batch loops
// that generate many chains share one index instead of rescanning a flat map.
func GenerateChainIndex(canonical string, idx *SlugIndex) ([]string, []SlugMapping, error) {
	if canonical == "/" {
		return nil, nil, nil
	}
	parts := strings.Split(strings.TrimPrefix(canonical, "/"), "/")
	parent := "/"
	var tags []string
	var mappings []SlugMapping
	var slugChain []string
	for _, seg := range parts[:len(parts)-1] {
		slug, ok := idx.Get(parent, seg)
		if !ok {
			hashLen := 8
			collided := true
			for _, h := range []int{8, 13, 26} {
				hashLen = h
				slug = SegmentSlug(seg, h)
				if !idx.Taken(parent, slug) {
					collided = false
					break
				}
			}
			if collided {
				return nil, nil, apperr.New(apperr.ErrSlugCollision, fmt.Sprintf("slug collision for segment %q under %s", seg, parent))
			}
			mappings = append(mappings, SlugMapping{
				ParentCanonical: parent,
				Segment:         seg,
				Slug:            slug,
				HashLen:         hashLen,
			})
			idx.Put(parent, seg, slug)
		}
		slugChain = append(slugChain, slug)
		tags = append(tags, "#td_"+strings.Join(slugChain, "_"))
		if parent == "/" {
			parent = "/" + seg
		} else {
			parent = parent + "/" + seg
		}
	}
	return tags, mappings, nil
}
