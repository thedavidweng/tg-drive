package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"

	apperr "github.com/thedavidweng/tg-drive/core/errors"
	"github.com/thedavidweng/tg-drive/core/fsmodel"
)

// LSEntry is one directory listing entry.
//
// The td ls --json wire shape is contract-tested: file entries always carry
// hash (see MarshalJSON); dir entries keep their historical key set.
type LSEntry struct {
	Name string `json:"name"`
	Path string `json:"path"`
	Type string `json:"type"`
	Size int64  `json:"size,omitempty"`
	// Hash is the stored BLAKE3 content hash ("blake3:<hex>"); empty when
	// unknown, e.g. rows adopted without --hash. Emitted only for file
	// entries, where it is always present (possibly "") so no-download
	// integrity audits can rely on the key.
	Hash      string `json:"-"`
	Status    string `json:"status,omitempty"`
	Ephemeral bool   `json:"ephemeral,omitempty"`
	// UpdatedAt is the RFC3339 time the row last changed. It stays out of
	// the ls --json wire shape; front ends that render a date read it here.
	UpdatedAt string `json:"-"`
}

// lsFileJSON is the wire shape of a file entry in ls --json output.
type lsFileJSON struct {
	Name      string `json:"name"`
	Path      string `json:"path"`
	Type      string `json:"type"`
	Size      int64  `json:"size,omitempty"`
	Hash      string `json:"hash"`
	Status    string `json:"status,omitempty"`
	Ephemeral bool   `json:"ephemeral,omitempty"`
}

// lsDirJSON is the wire shape of a directory entry; it predates the hash
// field and must not grow one.
type lsDirJSON LSEntry

// MarshalJSON pins the ls --json entry contract: file entries always carry
// hash — the stored blake3 value, "" when unknown — while dir entries keep
// their historical key set. Fields that never reach the wire (UpdatedAt)
// are excluded here by construction.
func (e LSEntry) MarshalJSON() ([]byte, error) {
	if e.Type == "file" {
		return json.Marshal(lsFileJSON{
			Name: e.Name, Path: e.Path, Type: e.Type, Size: e.Size,
			Hash: e.Hash, Status: e.Status, Ephemeral: e.Ephemeral,
		})
	}
	return json.Marshal(lsDirJSON(e))
}

// ListDir lists children of a remote path.
func (a *App) ListDir(ctx context.Context, remotePath string) ([]LSEntry, error) {
	// Trailing slashes are accepted directory intent; canonical paths drop
	// them (fsmodel rejects them outright).
	p, err := fsmodel.NormalizeCanonicalPath(strings.TrimRight(remotePath, "/"))
	if err != nil {
		return nil, err
	}
	ch, err := a.channel(ctx)
	if err != nil {
		return nil, err
	}
	ctx = ch.telegramContext(ctx)
	channelID := ch.rowID
	prefix := p
	if prefix != "/" {
		prefix += "/"
	}
	lower, upper, bounded := pathPrefixBounds(prefix)
	fileRange := ""
	args := []any{channelID}
	if bounded {
		fileRange = " and canonical_path >= ? and canonical_path < ?"
		args = append(args, lower, upper)
	}
	args = append(args, channelID, p)
	rows, err := a.DB.Raw().QueryContext(ctx, fmt.Sprintf(`
		select canonical_path, display_name, 'file' as type, coalesce(size,0), status, 0, coalesce(content_hash,''), updated_at
		from files where channel_id=? and status='active'%s
		union
		select canonical_path, display_name, 'dir', 0, '', ephemeral, '', updated_at
		from nodes where channel_id=? and type='dir' and parent_path=?
		order by type desc, display_name`, fileRange), args...)
	if err != nil {
		return nil, apperr.Wrap(apperr.ErrDB, "ls", err)
	}
	defer func() { _ = rows.Close() }()
	seen := map[string]bool{}
	var out []LSEntry
	for rows.Next() {
		var fullPath, name, typ, status, contentHash, updatedAt string
		var size int64
		var ephemeral int
		if err := rows.Scan(&fullPath, &name, &typ, &size, &status, &ephemeral, &contentHash, &updatedAt); err != nil {
			return nil, err
		}
		childName := name
		if typ == "file" {
			rel := strings.TrimPrefix(fullPath, prefix)
			if strings.Contains(rel, "/") {
				childName = strings.Split(rel, "/")[0]
				typ = "dir"
				fullPath = prefix + childName
			} else {
				childName = name
			}
		}
		if seen[fullPath] {
			continue
		}
		seen[fullPath] = true
		entry := LSEntry{Name: childName, Path: fullPath, Type: typ, Size: size, Status: status, Ephemeral: ephemeral == 1, UpdatedAt: updatedAt}
		if typ == "file" {
			entry.Hash = contentHash
		}
		out = append(out, entry)
	}
	if len(out) == 0 && p != "/" {
		// Nothing under p: it is either a file (list it, like Unix ls), an
		// empty directory (empty listing), or absent (error).
		row, found, err := a.DB.ActiveByPath(ctx, channelID, p)
		switch {
		case err != nil:
			return nil, apperr.Wrap(apperr.ErrDB, "ls", err)
		case found:
			return []LSEntry{{Name: row.DisplayName, Path: p, Type: "file", Size: row.Size.Int64, Hash: row.ContentHash.String, Status: row.Status, UpdatedAt: row.UpdatedAt}}, nil
		default:
			var one int
			dirErr := a.DB.Raw().QueryRowContext(ctx, `select 1 from nodes where channel_id=? and canonical_path=? and type='dir'`, channelID, p).Scan(&one)
			if dirErr == sql.ErrNoRows {
				return nil, apperr.New(apperr.ErrRemoteNotFound, fmt.Sprintf("remote path %q not found", p))
			}
			if dirErr != nil {
				return nil, apperr.Wrap(apperr.ErrDB, "ls", dirErr)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Type != out[j].Type {
			return out[i].Type == "dir"
		}
		return out[i].Name < out[j].Name
	})
	return out, nil
}

func pathPrefixBounds(prefix string) (string, string, bool) {
	if prefix == "/" {
		return "", "", false
	}
	runes := []rune(prefix)
	runes[len(runes)-1]++
	return prefix, string(runes), true
}

// TreeNode is a tree entry.
type TreeNode struct {
	Path     string     `json:"path"`
	Name     string     `json:"name"`
	Type     string     `json:"type"`
	Children []TreeNode `json:"children,omitempty"`
}

type treeBuilder struct {
	root     string
	children map[string][]TreeNode
	dirs     map[string]bool
}

func newTreeBuilder(root string) *treeBuilder {
	return &treeBuilder{
		root:     root,
		children: make(map[string][]TreeNode, 16),
		dirs:     make(map[string]bool, 16),
	}
}

func (b *treeBuilder) addChild(parent string, node TreeNode) {
	children := b.children[parent]
	if children == nil {
		children = make([]TreeNode, 0, 4)
	}
	b.children[parent] = append(children, node)
}

func splitTreePath(path string) (string, string) {
	if path == "/" {
		return "", ""
	}
	slash := strings.LastIndexByte(path, '/')
	parent := "/"
	if slash > 0 {
		parent = path[:slash]
	}
	return parent, path[slash+1:]
}

func treeParentAndBase(path string) (string, string) {
	slash := strings.LastIndexByte(path, '/')
	if slash <= 0 {
		return "/", ""
	}
	baseStart := 0
	for i := slash - 1; i >= 0; i-- {
		if path[i] == '/' {
			baseStart = i + 1
			break
		}
	}
	return path[:slash], path[baseStart:slash]
}

func (b *treeBuilder) ensureDir(path, displayName string) {
	if path == b.root || path == "" {
		return
	}
	if b.dirs[path] {
		return
	}
	parent, parentBase := treeParentAndBase(path)
	b.ensureDir(parent, parentBase)
	if displayName == "" {
		_, displayName = splitTreePath(path)
	}
	b.dirs[path] = true
	b.addChild(parent, TreeNode{Path: path, Name: displayName, Type: "dir"})
}

func (b *treeBuilder) addDir(path, displayName string) {
	b.ensureDir(path, displayName)
}

func (b *treeBuilder) addFile(path, displayName string) {
	parent, parentBase := treeParentAndBase(path)
	b.ensureDir(parent, parentBase)
	b.addChild(parent, TreeNode{Path: path, Name: displayName, Type: "file"})
}

func (b *treeBuilder) hasChildren() bool {
	return len(b.children) != 0
}

func (b *treeBuilder) materialize(dir string, maxDepth int) []TreeNode {
	out := b.children[dir]
	slices.SortFunc(out, func(a, b TreeNode) int {
		if a.Type != b.Type {
			if a.Type == "dir" {
				return -1
			}
			return 1
		}
		return strings.Compare(a.Name, b.Name)
	})
	for i := range out {
		if out[i].Type == "dir" && maxDepth > 1 {
			out[i].Children = b.materialize(out[i].Path, maxDepth-1)
		}
	}
	return out
}

// Tree builds a directory tree up to maxDepth.
func (a *App) Tree(ctx context.Context, remotePath string, maxDepth int) ([]TreeNode, error) {
	p, err := fsmodel.NormalizeCanonicalPath(strings.TrimRight(remotePath, "/"))
	if err != nil {
		return nil, err
	}
	ch, err := a.channel(ctx)
	if err != nil {
		return nil, err
	}
	ctx = ch.telegramContext(ctx)
	if maxDepth == 0 {
		maxDepth = 32
	}
	prefix := p
	if prefix != "/" {
		prefix += "/"
	}
	lower, upper, bounded := pathPrefixBounds(prefix)
	pathRange := ""
	rangeArgs := []any{}
	if bounded {
		pathRange = " and canonical_path >= ? and canonical_path < ?"
		rangeArgs = append(rangeArgs, lower, upper)
	}
	builder := newTreeBuilder(p)
	scanRows := func(query string, args []any, add func(path, name string)) error {
		rows, err := a.DB.Raw().QueryContext(ctx, query, args...)
		if err != nil {
			return apperr.Wrap(apperr.ErrDB, "tree", err)
		}
		defer func() { _ = rows.Close() }()
		for rows.Next() {
			var path, name string
			if err := rows.Scan(&path, &name); err != nil {
				return apperr.Wrap(apperr.ErrDB, "read tree", err)
			}
			add(path, name)
		}
		if err := rows.Err(); err != nil {
			return apperr.Wrap(apperr.ErrDB, "read tree", err)
		}
		return nil
	}
	fileArgs := append([]any{ch.rowID}, rangeArgs...)
	if err := scanRows(fmt.Sprintf(`select canonical_path, display_name from files where channel_id=? and status='active'%s order by canonical_path`, pathRange), fileArgs, builder.addFile); err != nil {
		return nil, err
	}
	dirArgs := append([]any{ch.rowID}, rangeArgs...)
	if err := scanRows(fmt.Sprintf(`select canonical_path, display_name from nodes where channel_id=? and type='dir'%s order by canonical_path`, pathRange), dirArgs, builder.addDir); err != nil {
		return nil, err
	}
	if !builder.hasChildren() && p != "/" {
		var path, name string
		fileErr := a.DB.Raw().QueryRowContext(ctx, `select canonical_path, display_name from files where channel_id=? and status='active' and canonical_path=?`, ch.rowID, p).Scan(&path, &name)
		switch {
		case fileErr == nil:
			return []TreeNode{{Path: path, Name: name, Type: "file"}}, nil
		case fileErr != sql.ErrNoRows:
			return nil, apperr.Wrap(apperr.ErrDB, "read tree", fileErr)
		}
		var one int
		dirErr := a.DB.Raw().QueryRowContext(ctx, `select 1 from nodes where channel_id=? and type='dir' and canonical_path=?`, ch.rowID, p).Scan(&one)
		if dirErr == sql.ErrNoRows {
			return nil, apperr.New(apperr.ErrRemoteNotFound, fmt.Sprintf("remote path %q not found", p))
		}
		if dirErr != nil {
			return nil, apperr.Wrap(apperr.ErrDB, "read tree", dirErr)
		}
	}
	return builder.materialize(p, maxDepth), nil
}
