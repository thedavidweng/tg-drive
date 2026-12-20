package sqlitestore

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"

	"github.com/thedavidweng/tg-drive/adapters/native/fileperm"
	apperr "github.com/thedavidweng/tg-drive/core/errors"
	"github.com/thedavidweng/tg-drive/core/fsmodel"
	"github.com/thedavidweng/tg-drive/core/model"
	_ "modernc.org/sqlite"
)

// DB wraps SQLite with migrations and helpers.
type DB struct {
	sql *sql.DB
}

// dsn builds the connection string. Pragmas ride in the DSN so every pooled
// connection enforces them; executing them once on one connection (the old
// behavior) left foreign_keys off on every other connection the pool opened.
// _txlock=immediate makes write transactions take the write lock up front, so
// concurrent processes queue on busy_timeout instead of failing mid-transaction
// on a deferred-to-write upgrade.
func dsn(path string) string {
	return path + "?_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=temp_store(MEMORY)&_pragma=cache_size(-16000)&_txlock=immediate"
}

// maxPoolConns caps the connection pool. A CLI rarely needs more than a
// handful of concurrent statements, and WAL allows exactly one writer anyway.
const maxPoolConns = 4

// Open opens or creates the database with required pragmas.
func Open(path string) (*DB, error) {
	if strings.ContainsAny(path, "?#") {
		return nil, apperr.New(apperr.ErrConfigInvalid,
			"database path must not contain '?' or '#' (reserved by the connection DSN): "+path)
	}
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, apperr.Wrap(apperr.ErrDB, "create database directory", err)
		}
	}
	// Pre-create the file owner-only: SQLite gives the -wal and -shm
	// sidecars the main file's mode, so this keeps all three private.
	if f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600); err == nil {
		_ = f.Close()
	}
	sqlDB, err := sql.Open("sqlite", dsn(path))
	if err != nil {
		return nil, apperr.Wrap(apperr.ErrDB, "open database", err)
	}
	sqlDB.SetMaxOpenConns(maxPoolConns)
	sqlDB.SetMaxIdleConns(maxPoolConns)
	d := &DB{sql: sqlDB}
	if err := d.init(); err != nil {
		_ = sqlDB.Close()
		return nil, err
	}
	// Best effort: a loosened DB (copied, restored from backup) is tightened
	// on next open; td doctor reports files that stay readable by others.
	for _, p := range []string{path, path + "-wal", path + "-shm"} {
		_ = fileperm.Restrict(p)
	}
	return d, nil
}

// Close closes the database.
func (d *DB) Close() error {
	return d.sql.Close()
}

// Raw returns underlying sql.DB.
func (d *DB) Raw() *sql.DB { return d.sql }

// JournalMode returns current journal_mode.
func (d *DB) JournalMode(ctx context.Context) (string, error) {
	var mode string
	err := d.sql.QueryRowContext(ctx, "pragma journal_mode").Scan(&mode)
	return mode, err
}

// WithTx runs fn in a transaction.
func (d *DB) WithTx(ctx context.Context, fn func(tx *sql.Tx) error) error {
	tx, err := d.sql.BeginTx(ctx, nil)
	if err != nil {
		return apperr.Wrap(apperr.ErrDB, "begin tx", err)
	}
	if err := fn(tx); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}

// ActivePaths returns active and pending paths for conflict checks.
func (d *DB) ActivePaths(ctx context.Context, channelID int64) ([]struct {
	Path  string
	IsDir bool
}, error,
) {
	rows, err := d.sql.QueryContext(ctx, `
		select canonical_path, 0 from files where channel_id=? and status in ('active','pending')
		union
		select canonical_path, 1 from nodes where channel_id=? and type='dir'`, channelID, channelID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []struct {
		Path  string
		IsDir bool
	}
	for rows.Next() {
		var p string
		var isDir int
		if err := rows.Scan(&p, &isDir); err != nil {
			return nil, err
		}
		out = append(out, struct {
			Path  string
			IsDir bool
		}{p, isDir == 1})
	}
	return out, rows.Err()
}

// LoadSlugMap returns parent|segment -> slug mappings for a channel.
func (d *DB) LoadSlugMap(ctx context.Context, channelID model.ChannelID) (map[string]string, error) {
	rows, err := d.sql.QueryContext(ctx, `
		select parent_canonical_path, segment, slug
		from path_segment_slugs where channel_id=?`, channelID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make(map[string]string)
	for rows.Next() {
		var parent, segment, slug string
		if err := rows.Scan(&parent, &segment, &slug); err != nil {
			return nil, err
		}
		out[parent+"|"+segment] = slug
	}
	return out, rows.Err()
}

// RunDirectoryGC removes derived directory nodes without active descendants.
// It runs as a single transaction: a GC interrupted halfway cannot leave the
// node table diverging from the active file set.
func (d *DB) RunDirectoryGC(ctx context.Context, channelID int64) error {
	return d.WithTx(ctx, func(tx *sql.Tx) error {
		dirRows, err := tx.QueryContext(ctx, `
			select canonical_path from nodes
			where channel_id=? and type='dir' and derived=1 and ephemeral=0`, channelID)
		if err != nil {
			return err
		}
		var dirs []string
		for dirRows.Next() {
			var p string
			if err := dirRows.Scan(&p); err != nil {
				_ = dirRows.Close()
				return err
			}
			dirs = append(dirs, p)
		}
		if err := dirRows.Err(); err != nil {
			_ = dirRows.Close()
			return err
		}
		_ = dirRows.Close()
		fileRows, err := tx.QueryContext(ctx, `
			select canonical_path from files where channel_id=? and status='active'`, channelID)
		if err != nil {
			return err
		}
		var files []string
		for fileRows.Next() {
			var p string
			if err := fileRows.Scan(&p); err != nil {
				_ = fileRows.Close()
				return err
			}
			files = append(files, p)
		}
		if err := fileRows.Err(); err != nil {
			_ = fileRows.Close()
			return err
		}
		_ = fileRows.Close()
		remove := fsmodel.GCDirectories(dirs, files)
		const chunkSize = 200
		for start := 0; start < len(remove); start += chunkSize {
			end := start + chunkSize
			if end > len(remove) {
				end = len(remove)
			}
			chunk := remove[start:end]
			args := make([]any, 0, len(chunk)+1)
			args = append(args, channelID)
			var placeholders strings.Builder
			placeholders.Grow(len(chunk) * 2)
			for i, p := range chunk {
				if i > 0 {
					placeholders.WriteByte(',')
				}
				placeholders.WriteByte('?')
				args = append(args, p)
			}
			if _, err := tx.ExecContext(ctx, `
				delete from nodes where channel_id=? and derived=1 and canonical_path in (`+placeholders.String()+`)`, args...); err != nil {
				return err
			}
		}
		return nil
	})
}
