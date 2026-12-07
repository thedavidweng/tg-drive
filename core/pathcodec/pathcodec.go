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
// from path_segment_slugs.
func NewSlugIndex(existing map[string]string) *SlugIndex {
	idx := &SlugIndex{byKey: existing, takenByParent: map[string]map[string]bool{}}
	if idx.byKey == nil {
		idx.byKey = map[string]string{}
	}
	for k, v := range existing {
		parent, _, _ := strings.Cut(k, "|")
		idx.markTaken(parent, v)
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
	return idx.takenByParent[parent][slug]
}

// Put records the assignment of slug to segment under parent.
func (idx *SlugIndex) Put(parent, segment, slug string) {
	idx.byKey[SlugKey(parent, segment)] = slug
	idx.markTaken(parent, slug)
}

func (idx *SlugIndex) markTaken(parent, slug string) {
	taken := idx.takenByParent[parent]
	if taken == nil {
		taken = map[string]bool{}
		idx.takenByParent[parent] = taken
	}
	taken[slug] = true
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
