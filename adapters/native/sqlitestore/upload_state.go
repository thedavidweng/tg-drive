package sqlitestore

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"strings"
	"time"

	apperr "github.com/thedavidweng/tg-drive/core/errors"
	"github.com/thedavidweng/tg-drive/core/telegram"
)

var _ telegram.ResumableStore = (*DB)(nil)

func joinInts(nums []int) string {
	if len(nums) == 0 {
		return ""
	}
	var b strings.Builder
	b.Grow(len(nums) * 4)
	var scratch [20]byte
	for i, n := range nums {
		if i > 0 {
			b.WriteByte(',')
		}
		_, _ = b.Write(strconv.AppendInt(scratch[:0], int64(n), 10))
	}
	return b.String()
}

func splitInts(s string) []int {
	if s == "" {
		return nil
	}
	out := make([]int, 0, strings.Count(s, ",")+1)
	for p := range strings.SplitSeq(s, ",") {
		n, err := strconv.Atoi(strings.TrimSpace(p))
		if err != nil {
			continue
		}
		out = append(out, n)
	}
	return out
}

// fileRowIDFromKey extracts the files.id an upload-state key refers to. Keys
// are "file:<row id>"; the file_id column is the foreign key to that row.
func fileRowIDFromKey(key string) (int64, error) {
	rest, ok := strings.CutPrefix(key, "file:")
	if !ok {
		return 0, apperr.Wrap(apperr.ErrDB, "save upload state", fmt.Errorf("upload state key %q is not file-anchored", key))
	}
	id, err := strconv.ParseInt(rest, 10, 64)
	if err != nil || id <= 0 {
		return 0, apperr.Wrap(apperr.ErrDB, "save upload state", fmt.Errorf("upload state key %q has no valid file row id", key))
	}
	return id, nil
}

// LoadUploadState loads resumable upload state.
func (d *DB) LoadUploadState(ctx context.Context, key string) (*telegram.UploadState, error) {
	var st telegram.UploadState
	var confirmed string
	err := d.sql.QueryRowContext(ctx, `
		select telegram_file_id, content_hash, part_size, total_parts, total_bytes, confirmed_parts, confirmed_bytes, updated_at
		from upload_progress where key=?`, key).Scan(
		&st.FileID, &st.ContentHash, &st.PartSize, &st.TotalParts, &st.TotalBytes, &confirmed, &st.ConfirmedBytes, new(string),
	)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	st.ConfirmedParts = splitInts(confirmed)
	return &st, nil
}

// SaveUploadState persists resumable upload state.
func (d *DB) SaveUploadState(ctx context.Context, key string, st *telegram.UploadState) error {
	fileRowID, err := fileRowIDFromKey(key)
	if err != nil {
		return err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	_, err = d.sql.ExecContext(ctx, `
		insert into upload_progress(key,file_id,telegram_file_id,content_hash,part_size,total_parts,total_bytes,confirmed_parts,confirmed_bytes,updated_at)
		values(?,?,?,?,?,?,?,?,?,?)
		on conflict(key) do update set file_id=excluded.file_id, telegram_file_id=excluded.telegram_file_id, content_hash=excluded.content_hash,
			part_size=excluded.part_size, total_parts=excluded.total_parts, total_bytes=excluded.total_bytes,
			confirmed_parts=excluded.confirmed_parts, confirmed_bytes=excluded.confirmed_bytes, updated_at=excluded.updated_at`,
		key, fileRowID, st.FileID, st.ContentHash, st.PartSize, st.TotalParts, st.TotalBytes, joinInts(st.ConfirmedParts), st.ConfirmedBytes, now)
	return err
}

// DeleteUploadState removes resumable upload state.
func (d *DB) DeleteUploadState(ctx context.Context, key string) error {
	_, err := d.sql.ExecContext(ctx, `delete from upload_progress where key=?`, key)
	return err
}

// DeleteUploadStateByFile removes resumable state belonging to one file row
// (GC for superseded or abandoned uploads).
func (d *DB) DeleteUploadStateByFile(ctx context.Context, fileID int64) error {
	_, err := d.sql.ExecContext(ctx, `delete from upload_progress where file_id=?`, fileID)
	return err
}

// CountUploadStates reports how many resumable-upload states are persisted.
func (d *DB) CountUploadStates(ctx context.Context) (int, error) {
	var n int
	err := d.sql.QueryRowContext(ctx, `select count(*) from upload_progress`).Scan(&n)
	return n, err
}
