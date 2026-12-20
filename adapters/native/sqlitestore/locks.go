package sqlitestore

import (
	"context"
	"fmt"
	"time"

	apperr "github.com/thedavidweng/tg-drive/core/errors"
)

// LockKey builds an operation lock key.
func LockKey(channelID int64, canonicalPath string) string {
	return fmt.Sprintf("path:%d:%s", channelID, canonicalPath)
}

// AcquireLock acquires the lock, re-entrant for the same owner, or takes over
// a stale (expired) lock. Lock timestamps are RFC3339Nano UTC strings written
// by this package; the comparisons below rely on that lexicographic ordering.
// It is a single conditional write so two racing
// processes cannot both observe a free lock: the loser gets the typed
// operation-locked error rather than a raw database-busy failure.
func (d *DB) AcquireLock(ctx context.Context, key, owner string, ttl time.Duration) error {
	now := time.Now().UTC()
	expires := now.Add(ttl)
	res, err := d.sql.ExecContext(ctx, `
		insert into operation_locks(key, owner_token, acquired_at, expires_at) values(?,?,?,?)
		on conflict(key) do update set owner_token=excluded.owner_token, acquired_at=excluded.acquired_at, expires_at=excluded.expires_at
		where operation_locks.owner_token = excluded.owner_token
		   or operation_locks.expires_at < ?`,
		key, owner, now.Format(time.RFC3339Nano), expires.Format(time.RFC3339Nano), now.Format(time.RFC3339Nano))
	if err != nil {
		return apperr.Wrap(apperr.ErrDB, "acquire lock", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return apperr.New(apperr.ErrOperationLocked, "path is locked by another operation")
	}
	return nil
}

// RenewLock extends a held lock. It fails with the typed locked error when the
// lock was lost (taken over after expiry), so long operations abort instead of
// running unprotected.
func (d *DB) RenewLock(ctx context.Context, key, owner string, ttl time.Duration) error {
	expires := time.Now().UTC().Add(ttl).Format(time.RFC3339Nano)
	res, err := d.sql.ExecContext(ctx, `update operation_locks set expires_at=? where key=? and owner_token=?`,
		expires, key, owner)
	if err != nil {
		return apperr.Wrap(apperr.ErrDB, "renew lock", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return apperr.New(apperr.ErrOperationLocked, "operation lock was lost; aborting")
	}
	return nil
}

// ReleaseLock releases locks owned by owner.
func (d *DB) ReleaseLock(ctx context.Context, key, owner string) error {
	_, err := d.sql.ExecContext(ctx, `delete from operation_locks where key=? and owner_token=?`, key, owner)
	return err
}

// LockHeld reports whether a live (unexpired) lock exists for key.
func (d *DB) LockHeld(ctx context.Context, key string) (bool, error) {
	var n int
	err := d.sql.QueryRowContext(ctx, `select count(*) from operation_locks where key=? and expires_at > ?`,
		key, time.Now().UTC().Format(time.RFC3339Nano)).Scan(&n)
	if err != nil {
		return false, err
	}
	return n > 0, nil
}
