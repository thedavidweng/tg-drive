package fsmodel

import (
	"fmt"
	"strings"

	apperr "github.com/thedavidweng/tg-drive/core/errors"
)

// PathIndex is the O(1) lookup form of a tree's active paths: which paths
// are files, which are directories, and which directories have active file
// descendants. Conflict and rename checks that scan an []ActivePath per
// query (O(N) each, O(N^2) over a batch) run against it in constant time.
type PathIndex struct {
	entries   map[string]bool // path -> isDir
	dirsInUse map[string]bool // dir path with active file descendants
}

// NewPathIndex indexes active paths. Directories are recorded as
// directories; files also mark their ancestor directories in use.
func NewPathIndex(active []ActivePath) *PathIndex {
	p := &PathIndex{entries: map[string]bool{}, dirsInUse: map[string]bool{}}
	for _, ap := range active {
		if ap.IsDir {
			canon := strings.TrimSuffix(ap.Canonical, "/")
			p.setDir(canon)
			p.markAncestorsInUse(canon)
		} else {
			p.AddFile(ap.Canonical)
		}
	}
	return p
}

// setDir records a directory unless a file already claims the path: in an
// inconsistent tree the file entry is the more specific conflict signal, so
// ancestor bookkeeping never downgrades it.
func (p *PathIndex) setDir(canonical string) {
	if isDir, ok := p.entries[canonical]; !ok || isDir {
		p.entries[canonical] = true
	}
}

// markAncestorsInUse records that the ancestor directories of canonical have
// active descendants.
func (p *PathIndex) markAncestorsInUse(canonical string) {
	walkAncestorsNearest(canonical, func(anc string) {
		p.setDir(anc)
		p.dirsInUse[anc] = true
	})
}

// AddFile records a file path and marks its ancestor directories in use.
func (p *PathIndex) AddFile(canonical string) {
	p.entries[canonical] = false
	p.markAncestorsInUse(canonical)
}

// HasFile reports whether a file sits exactly at canonical.
func (p *PathIndex) HasFile(canonical string) bool {
	isDir, ok := p.entries[canonical]
	return ok && !isDir
}

// HasDir reports whether a directory sits exactly at canonical.
func (p *PathIndex) HasDir(canonical string) bool {
	isDir, ok := p.entries[canonical]
	return ok && isDir
}

// CheckConflict rejects file/dir collisions for a destination file path:
// the destination already exists, an ancestor of the destination is a file,
// or the destination sits at a directory position (has active descendants).
// allowReplaceFile exempts an existing file exactly at the destination
// (the caller supersedes or adopts it); directories always conflict.
func (p *PathIndex) CheckConflict(dest string, allowReplaceFile bool) error {
	dest = strings.TrimSuffix(dest, "/")
	var ancestorErr error
	walkAncestorsRootFirst(dest, func(anc string) bool {
		if isDir, ok := p.entries[anc]; ok && !isDir {
			ancestorErr = apperr.New(apperr.ErrPathAncestorIsFile, "ancestor path is a file: "+anc)
			return false
		}
		return true
	})
	if ancestorErr != nil {
		return ancestorErr
	}
	if p.dirsInUse[dest] {
		return apperr.New(apperr.ErrPathIsDirectory, "destination has active descendants: "+dest)
	}
	if isDir, ok := p.entries[dest]; ok {
		if isDir {
			return apperr.New(apperr.ErrPathIsDirectory, "destination is a directory: "+dest)
		}
		if !allowReplaceFile {
			return apperr.New(apperr.ErrPathExists, "file exists at destination: "+dest)
		}
	}
	return nil
}

// NextFreeName returns the first free conflict-rename candidate for dest
// ("name (1).ext", "name (2).ext", ...). A candidate is free when nothing in
// the index occupies it and it is not in extraUsed (names claimed by the
// caller's own batch outside the index).
func (p *PathIndex) NextFreeName(dest string, extraUsed map[string]bool) (string, error) {
	base := BaseName(dest)
	prefix := ParentPath(dest)
	if prefix != "/" {
		prefix += "/"
	}
	for i := 1; i <= 1000; i++ {
		candidate, err := NormalizeCanonicalPath(prefix + ConflictRenameCandidate(base, i))
		if err != nil {
			continue
		}
		if _, occupied := p.entries[candidate]; occupied {
			continue
		}
		if extraUsed[candidate] {
			continue
		}
		return candidate, nil
	}
	return "", apperr.New(apperr.ErrPathExists,
		fmt.Sprintf("no free auto-rename candidate for %q", dest))
}
