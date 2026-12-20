package service

import (
	"context"
	"database/sql"
	"fmt"
	"maps"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/thedavidweng/tg-drive/adapters/native/sqlitestore"
	apperr "github.com/thedavidweng/tg-drive/core/errors"
	"github.com/thedavidweng/tg-drive/core/fsmodel"
	"github.com/thedavidweng/tg-drive/core/telegram"
)

// DeleteOptions controls td rm behavior.
type DeleteOptions struct {
	// Tombstone forces tombstone mode regardless of configured delete.mode.
	Tombstone bool
	// AllowStaleManifest downgrades a failed manifest redaction/removal to a
	// warning instead of an error.
	AllowStaleManifest bool
	// Confirm is the ADR 0003 confirmation a delete requires.
	Confirm bool
}

// Validate rejects an unconfirmed delete. DeleteFile applies it first; front
// ends may call it before opening anything so the gate fails fast.
func (o DeleteOptions) Validate() error {
	if !o.Confirm {
		return apperr.New(apperr.ErrConfirmationRequired, "deleting a remote file requires --confirm")
	}
	return nil
}

// DeleteResult reports how a file or directory was removed. Directory deletes
// commit each file independently, so Deleted and Failed describe durable
// progress when a later Telegram mutation stops the batch.
type DeleteResult struct {
	Mode          string `json:"mode"`
	Path          string `json:"path"`
	OperationID   string `json:"operation_id,omitempty"`
	StaleManifest bool   `json:"stale_manifest,omitempty"`
	Deleted       int    `json:"deleted,omitempty"`
	Failed        int    `json:"failed,omitempty"`
	Remaining     int    `json:"remaining,omitempty"`
}

// DeleteFile removes a remote file or all indexed files below a directory
// according to the delete policy. Directory members commit independently, so
// a failed Telegram mutation leaves the completed rows retired and a retry
// processes only the remaining active rows.
func (a *App) DeleteFile(ctx context.Context, remotePath string, opts DeleteOptions) (*DeleteResult, error) {
	if err := opts.Validate(); err != nil {
		return nil, err
	}
	p, err := fsmodel.NormalizeCanonicalPath(remotePath)
	if err != nil {
		return nil, err
	}
	ch, err := a.channel(ctx)
	if err != nil {
		return nil, err
	}
	ctx = ch.telegramContext(ctx)
	active, err := a.activePaths(ctx, ch.rowID)
	if err != nil {
		return nil, err
	}
	var directory bool
	var children []string
	for _, ap := range active {
		if ap.IsDir && ap.Canonical == p {
			directory = true
		}
		if !ap.IsDir && (p == "/" || strings.HasPrefix(ap.Canonical, p+"/")) {
			directory = true
			children = append(children, ap.Canonical)
		}
	}
	if p == "/" {
		directory = true
	}
	if directory {
		sort.Strings(children)
		paths := append([]string{p}, children...)
		operationID := uuid.NewString()
		var out *DeleteResult
		lockErr := a.operate(ctx, ch, paths, func(ctx context.Context) (operationErr error) {
			mode := a.Cfg.Delete.Mode
			if opts.Tombstone {
				mode = "tombstone"
			}
			out = &DeleteResult{OperationID: operationID, Path: p, Mode: mode, Remaining: len(children)}
			if err := a.DB.StartDirectoryDelete(ctx, operationID, ch.rowID, p, mode, len(children), time.Now().UTC().Format(time.RFC3339)); err != nil {
				return err
			}
			var lastPath string
			update := func(ctx context.Context, status, lastPath, detail string) error {
				return a.DB.UpdateDirectoryDelete(ctx, operationID, status, lastPath, detail,
					out.Deleted, out.Failed, out.Remaining, time.Now().UTC().Format(time.RFC3339))
			}
			progress := directoryOperationProgress{ctx: ctx, update: update}
			defer progress.finalize(&operationErr, &lastPath)
			var firstErr error
			for _, child := range children {
				if err := ctx.Err(); err != nil {
					return telegram.MapError(err)
				}
				lastPath = child
				if err := progress.persist(child, ""); err != nil {
					return err
				}
				row, found, err := a.DB.ActiveByPath(ctx, ch.rowID, child)
				if err != nil {
					firstErr = apperr.Wrap(apperr.ErrDB, "lookup directory delete source", err)
					out.Failed++
					break
				}
				if !found {
					// A retry or repair may have retired this row after the
					// initial enumeration; it is already complete.
					out.Remaining--
					if err := progress.persist(child, ""); err != nil {
						return err
					}
					continue
				}
				res, err := a.deleteFileLocked(ctx, ch.rowID, ch.tgID, row, opts)
				if res != nil {
					out.Deleted++
					out.Remaining--
					out.StaleManifest = out.StaleManifest || res.StaleManifest
				}
				if err != nil {
					if res != nil && res.StaleManifest {
						if firstErr == nil {
							firstErr = err
						}
						if progressErr := progress.persist(child, err.Error()); progressErr != nil {
							return progressErr
						}
						continue
					}
					out.Failed++
					firstErr = err
					break
				}
				if err := progress.persist(child, ""); err != nil {
					return err
				}
			}
			if out.Remaining == 0 {
				if err := a.DB.WithTx(ctx, func(tx *sql.Tx) error {
					_, err := tx.ExecContext(ctx, `
						delete from nodes where channel_id=? and type='dir'
						and (?='/' or canonical_path=? or substr(canonical_path,1,length(?)+1)=?||'/')
						and not exists (
							select 1 from files where files.channel_id=nodes.channel_id and files.status='active'
							and substr(files.canonical_path,1,length(nodes.canonical_path)+1)=nodes.canonical_path||'/'
						)`, ch.rowID, p, p, p, p)
					if err != nil {
						return apperr.Wrap(apperr.ErrDB, "remove directory nodes", err)
					}
					return nil
				}); err != nil {
					return err
				}
			}
			return firstErr
		})
		if lockErr != nil {
			if out != nil {
				return out, withDeleteProgress(lockErr, out)
			}
			return nil, lockErr
		}
		return out, nil
	}
	row, found, err := a.DB.ActiveByPath(ctx, ch.rowID, p)
	if err != nil {
		return nil, apperr.Wrap(apperr.ErrDB, "lookup file", err)
	}
	if !found {
		return nil, apperr.New(apperr.ErrRemoteNotFound, fmt.Sprintf("remote path %q not found", p))
	}
	// Hold the path lock (with heartbeat renewal) for the whole delete: the
	// Telegram mutations and the index commit must be exclusive.
	var out *DeleteResult
	lockErr := a.operate(ctx, ch, []string{p}, func(ctx context.Context) error {
		res, err := a.deleteFileLocked(ctx, ch.rowID, ch.tgID, row, opts)
		out = res
		return err
	})
	return out, lockErr
}

func withDeleteProgress(err error, result *DeleteResult) error {
	if result == nil {
		return err
	}
	if ae, ok := apperr.As(err); ok {
		details := map[string]any{}
		maps.Copy(details, ae.Details)
		details["path"] = result.Path
		details["operation_id"] = result.OperationID
		details["deleted"] = result.Deleted
		details["failed"] = result.Failed
		details["remaining"] = result.Remaining
		return ae.WithDetails(details)
	}
	return err
}

func (a *App) deleteFileLocked(ctx context.Context, channelID, tgChID int64, row sqlitestore.FileRow, opts DeleteOptions) (*DeleteResult, error) {
	mode := a.Cfg.Delete.Mode
	if opts.Tombstone {
		mode = "tombstone"
	}
	now := time.Now().UTC().Format(time.RFC3339)
	retired, err := a.fileRecord(channelID, tgChID, row).Retire(ctx, mode)
	if err != nil {
		return nil, err
	}
	// The media mutation already succeeded (or the message was already
	// gone), so the row is marked deleted even when the record could not be
	// redacted or recorded; those failures surface afterwards.
	if err := a.DB.MarkDeleted(ctx, row.ID, now); err != nil {
		return nil, apperr.Wrap(apperr.ErrDB, "mark deleted", err)
	}
	out := &DeleteResult{Path: row.CanonicalPath, Mode: retired.mode, StaleManifest: retired.stale != nil}
	if err := a.DB.RunDirectoryGC(ctx, channelID); err != nil {
		return out, err
	}
	if retired.recordErr != nil {
		return nil, retired.recordErr
	}
	if err := retired.staleErr(row.CanonicalPath, opts.AllowStaleManifest); err != nil {
		return out, err
	}
	return out, nil
}
