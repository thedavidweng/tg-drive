package fsmodel

import (
	"path"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	apperr "github.com/thedavidweng/tg-drive/core/errors"
	"golang.org/x/text/unicode/norm"
)

func validateCanonicalSegment(seg string) error {
	if seg == "" {
		return apperr.New(apperr.ErrPathInvalid, "empty path segment")
	}
	if seg == "." || seg == ".." {
		return apperr.New(apperr.ErrPathInvalid, "path segment cannot be . or ..")
	}
	return nil
}

func validateASCIIPath(s string) (bool, error) {
	segStart := 1
	for i := 1; i < len(s); i++ {
		c := s[i]
		if c >= utf8.RuneSelf {
			return false, nil
		}
		if c == '/' {
			if err := validateCanonicalSegment(s[segStart:i]); err != nil {
				return true, err
			}
			segStart = i + 1
			continue
		}
		if c < 0x20 || c == 0x7f {
			return true, apperr.New(apperr.ErrPathInvalid, "control characters not allowed")
		}
	}
	return true, validateCanonicalSegment(s[segStart:])
}

func validateCanonicalPath(s string) error {
	segStart := 1
	for i := 1; i < len(s); {
		if s[i] == '/' {
			if err := validateCanonicalSegment(s[segStart:i]); err != nil {
				return err
			}
			segStart = i + 1
			i++
			continue
		}
		if s[i] < utf8.RuneSelf {
			if s[i] < 0x20 || s[i] == 0x7f {
				return apperr.New(apperr.ErrPathInvalid, "control characters not allowed")
			}
			i++
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		if unicode.IsControl(r) {
			return apperr.New(apperr.ErrPathInvalid, "control characters not allowed")
		}
		i += size
	}
	return validateCanonicalSegment(s[segStart:])
}

// NormalizeCanonicalPath normalizes a remote path per storage contract.
func NormalizeCanonicalPath(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" || s == "/" {
		return "/", nil
	}
	if strings.IndexByte(s, '\\') >= 0 {
		s = strings.ReplaceAll(s, "\\", "/")
	}
	if !strings.HasPrefix(s, "/") {
		s = "/" + s
	}
	ascii, err := validateASCIIPath(s)
	if err != nil {
		return "", err
	}
	if !ascii {
		s = norm.NFC.String(s)
		if err := validateCanonicalPath(s); err != nil {
			return "", err
		}
	}
	return s, nil
}

// BaseName returns the last segment of a canonical path.
func BaseName(canonical string) string {
	if canonical == "/" {
		return ""
	}
	return path.Base(canonical)
}

// ParentPath returns parent canonical path.
func ParentPath(canonical string) string {
	if canonical == "/" {
		return ""
	}
	p := path.Dir(canonical)
	if p == "." {
		return "/"
	}
	return p
}

// HumanParent returns parent path without leading slash for captions.
func HumanParent(canonical string) string {
	p := ParentPath(canonical)
	if p == "/" || p == "" {
		return ""
	}
	return strings.TrimPrefix(p, "/")
}

// AncestorPaths returns all ancestor paths from root to parent.
func AncestorPaths(canonical string) []string {
	if canonical == "/" {
		return nil
	}
	fast := cleanCanonicalShape(canonical)
	depth := 0
	for cur, ok := walkParent(canonical, fast); ok && cur != "/"; {
		depth++
		cur, ok = walkParent(cur, fast)
	}
	if depth == 0 {
		return nil
	}
	out := make([]string, depth)
	i := depth - 1
	for cur, ok := walkParent(canonical, fast); ok && cur != "/"; {
		out[i] = cur
		i--
		cur, ok = walkParent(cur, fast)
	}
	return out
}

func parentPrefix(canonical string) (string, bool) {
	slash := strings.LastIndexByte(canonical, '/')
	if slash <= 0 {
		return "", false
	}
	return canonical[:slash], true
}

func cleanCanonicalShape(canonical string) bool {
	if len(canonical) < 2 || canonical[0] != '/' || canonical[len(canonical)-1] == '/' {
		return false
	}
	cur := canonical
	for {
		slash := strings.LastIndexByte(cur, '/')
		if slash <= 0 {
			seg := cur[1:]
			return len(cur) > 1 && seg != "." && seg != ".."
		}
		seg := cur[slash+1:]
		if seg == "" || seg == "." || seg == ".." {
			return false
		}
		cur = cur[:slash]
	}
}

func walkParent(canonical string, fast bool) (string, bool) {
	if fast {
		return parentPrefix(canonical)
	}
	parent := ParentPath(canonical)
	return parent, parent != ""
}

func walkAncestorsNearest(canonical string, fn func(string)) {
	fast := cleanCanonicalShape(canonical)
	cur := canonical
	for {
		parent, ok := walkParent(cur, fast)
		if !ok || parent == "/" {
			return
		}
		fn(parent)
		cur = parent
	}
}

func walkAncestorsRootFirst(canonical string, fn func(string) bool) bool {
	return walkAncestorsRootFirstMode(canonical, cleanCanonicalShape(canonical), fn)
}

func walkAncestorsRootFirstMode(canonical string, fast bool, fn func(string) bool) bool {
	parent, ok := walkParent(canonical, fast)
	if !ok || parent == "/" {
		return true
	}
	if !walkAncestorsRootFirstMode(parent, fast, fn) {
		return false
	}
	return fn(parent)
}

// Segments returns path segments after leading slash.
func Segments(canonical string) []string {
	if canonical == "/" {
		return nil
	}
	return strings.Split(strings.TrimPrefix(canonical, "/"), "/")
}

// ActivePath describes an indexed path in the tree.
type ActivePath struct {
	Canonical string
	IsDir     bool
}

// CheckUploadConflict rejects file/dir collisions for a destination file path.
// It is the compatibility form of PathIndex.CheckConflict for callers that
// still carry an []ActivePath; anything checking more than one destination
// should build a PathIndex once instead.
func CheckUploadConflict(dest string, active []ActivePath) error {
	return NewPathIndex(active).CheckConflict(dest, false)
}

// MoveDestination resolves mv destination semantics.
func MoveDestination(from, to string, active []ActivePath) (string, error) {
	to, err := NormalizeCanonicalPath(to)
	if err != nil {
		return "", err
	}
	from, err = NormalizeCanonicalPath(from)
	if err != nil {
		return "", err
	}
	for _, a := range active {
		if a.IsDir && a.Canonical == to {
			return path.Join(to, BaseName(from)), nil
		}
	}
	return to, nil
}

// IsDirectorySource checks if from refers to an active directory.
func IsDirectorySource(from string, active []ActivePath) bool {
	for _, a := range active {
		if a.IsDir && a.Canonical == from {
			return true
		}
	}
	return false
}

// compoundExtensions are known multi-part extensions kept together when
// generating conflict rename candidates.
var compoundExtensions = []string{
	".tar.gz", ".tar.bz2", ".tar.xz", ".tar.zst", ".user.js", ".min.js", ".d.ts",
}

// SplitExtension splits a file name into stem and extension, keeping known
// compound extensions (e.g. archive.tar.gz -> "archive", ".tar.gz") together.
func SplitExtension(name string) (stem, ext string) {
	lower := strings.ToLower(name)
	for _, ce := range compoundExtensions {
		if strings.HasSuffix(lower, ce) && len(name) > len(ce) {
			return name[:len(name)-len(ce)], name[len(name)-len(ce):]
		}
	}
	ext = path.Ext(name)
	return strings.TrimSuffix(name, ext), ext
}

// ConflictRenameCandidate returns the nth rename candidate for a name:
// beach.jpg -> "beach (1).jpg", archive.tar.gz -> "archive (1).tar.gz".
func ConflictRenameCandidate(name string, n int) string {
	stem, ext := SplitExtension(name)
	return stem + " (" + strconv.Itoa(n) + ")" + ext
}

// DeriveDirectoryNodes returns directory nodes implied by file paths.
func DeriveDirectoryNodes(filePaths []string) map[string]string {
	nodes := make(map[string]string)
	for _, fp := range filePaths {
		walkAncestorsNearest(fp, func(anc string) {
			nodes[anc] = anc[strings.LastIndexByte(anc, '/')+1:]
		})
	}
	return nodes
}

// GCDirectories returns directory paths with no active descendants.
func GCDirectories(dirs, activeFiles []string) []string {
	activeSet := make(map[string]bool, len(activeFiles))
	for _, f := range activeFiles {
		walkAncestorsNearest(f, func(anc string) {
			activeSet[anc] = true
		})
	}
	var remove []string
	for _, d := range dirs {
		if !activeSet[d] {
			remove = append(remove, d)
		}
	}
	return remove
}
