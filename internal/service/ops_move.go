package service

import (
	"context"
	"fmt"
	"maps"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	apperr "github.com/thedavidweng/tg-drive/core/errors"
	"github.com/thedavidweng/tg-drive/core/fsmodel"
	"github.com/thedavidweng/tg-drive/core/telegram"
)

// MoveOptions controls td mv behavior.
type MoveOptions struct {
	// Confirm is the ADR 0003 confirmation a move requires.
	Confirm bool
}

// Validate rejects an unconfirmed move. MoveFile applies it first; front ends
// may call it before opening anything so the gate fails fast.
func (o MoveOptions) Validate() error {
	if !o.Confirm {
		return apperr.New(apperr.ErrConfirmationRequired, "moving a remote file requires --confirm")
	}
	return nil
}

// MoveFile moves or renames a remote file within the configured channel.
func (a *App) MoveFile(ctx context.Context, from, to string, opts MoveOptions) error {
	if err := opts.Validate(); err != nil {
		return err
	}
	src, err := fsmodel.NormalizeCanonicalPath(from)
	if err != nil {
		return err
	}
	ch, err := a.channel(ctx)
	if err != nil {
		return err
	}
	ctx = ch.telegramContext(ctx)
	channelID := ch.rowID
	active, err := a.activePaths(ctx, channelID)
	if err != nil {
		return err
	}
	if fsmodel.IsDirectorySource(src, active) {
		return a.moveDirectory(ctx, ch, src, to, active)
	}
	dst, err := fsmodel.MoveDestination(src, to, active)
	if err != nil {
		return err
	}
	if dst == src {
		return nil
	}
	// Validate the destination before any Telegram mutation.
	remaining := make([]fsmodel.ActivePath, 0, len(active))
	for _, ap := range active {
		if !ap.IsDir && ap.Canonical == src {
			continue
		}
		remaining = append(remaining, ap)
	}
	if err := fsmodel.NewPathIndex(remaining).CheckConflict(dst, false); err != nil {
		return err
	}
	srcRow, found, err := a.DB.ActiveByPath(ctx, channelID, src)
	if err != nil {
		return apperr.Wrap(apperr.ErrDB, "lookup source", err)
	}
	if !found {
		var otherChannel int64
		if scanErr := a.DB.Raw().QueryRowContext(ctx, `select channel_id from files where canonical_path=? and status='active' and channel_id != ? limit 1`,
			src, channelID).Scan(&otherChannel); scanErr == nil {
			return apperr.New(apperr.ErrCrossChannelMove, "source file belongs to a different channel; V1 supports same-channel moves only")
		}
		return apperr.New(apperr.ErrRemoteNotFound, fmt.Sprintf("remote path %q not found", src))
	}
	// Path locks (sorted) with heartbeat renewal: a move touching two paths
	// holds both for the whole operation regardless of duration.
	return a.operate(ctx, ch, []string{src, dst}, func(ctx context.Context) error {
		return a.fileRecord(channelID, ch.tgID, srcRow).Rename(ctx, dst)
	})
}

type directoryMoveScan struct {
	targetIsDir bool
	sources     []string
	remaining   []fsmodel.ActivePath
	movingDirs  []string
}

func scanDirectoryMove(src, to string, active []fsmodel.ActivePath) directoryMoveScan {
	scan := directoryMoveScan{remaining: make([]fsmodel.ActivePath, 0, len(active))}
	for _, ap := range active {
		inSource := ap.Canonical == src || strings.HasPrefix(ap.Canonical, src+"/")
		if ap.IsDir && ap.Canonical == to {
			scan.targetIsDir = true
		}
		if !ap.IsDir && strings.HasPrefix(ap.Canonical, src+"/") {
			scan.sources = append(scan.sources, ap.Canonical)
		}
		if !inSource {
			scan.remaining = append(scan.remaining, ap)
			continue
		}
		if ap.IsDir {
			scan.movingDirs = append(scan.movingDirs, ap.Canonical)
		}
	}
	sort.Strings(scan.sources)
	return scan
}

func (s directoryMoveScan) destinations(src, to string) ([]string, error) {
	remainingIdx := fsmodel.NewPathIndex(s.remaining)
	base := strings.TrimSuffix(to, "/")
	for _, dir := range s.movingDirs {
		dst := base + strings.TrimPrefix(dir, src)
		if remainingIdx.HasFile(dst) {
			return nil, apperr.New(apperr.ErrPathExists, "file exists at destination: "+dst)
		}
		for _, ancestor := range fsmodel.AncestorPaths(dst) {
			if remainingIdx.HasFile(ancestor) {
				return nil, apperr.New(apperr.ErrPathAncestorIsFile, "ancestor path is a file: "+ancestor)
			}
		}
	}
	destinations := make([]string, 0, len(s.sources))
	for _, source := range s.sources {
		dst := base + strings.TrimPrefix(source, src)
		if err := remainingIdx.CheckConflict(dst, false); err != nil {
			return nil, err
		}
		destinations = append(destinations, dst)
	}
	return destinations, nil
}

// moveDirectory applies the existing per-file rename protocol to every file
// below a directory. Validation and all path locks happen before Telegram is
// touched; a later remote failure leaves an explicit partial move that can be
// retried safely for the remaining source paths.
func (a *App) moveDirectory(ctx context.Context, ch *channelContext, src, to string, active []fsmodel.ActivePath) error {
	to, err := fsmodel.NormalizeCanonicalPath(to)
	if err != nil {
		return err
	}
	if to == src {
		return nil
	}
	if strings.HasPrefix(to+"/", src+"/") {
		return apperr.New(apperr.ErrPathConflict, "cannot move a directory into itself: "+to)
	}
	requestedDestination := to
	retryDestination, retrying, err := a.DB.DirectoryMoveRetryDestination(ctx, ch.rowID, src, requestedDestination)
	if err != nil {
		return err
	}
	scan := scanDirectoryMove(src, to, active)
	switch {
	case retrying:
		to = retryDestination
	case to == "/":
		to += fsmodel.BaseName(src)
	case scan.targetIsDir:
		to = strings.TrimSuffix(to, "/") + "/" + fsmodel.BaseName(src)
	}
	if to == src {
		return nil
	}
	sources := scan.sources
	destinations, err := scan.destinations(src, to)
	if err != nil {
		return err
	}
	locks := append(append([]string{src, to}, sources...), destinations...)
	operationID := uuid.NewString()
	moved, failed, remainingCount := 0, 0, len(sources)
	started := false
	err = a.operate(ctx, ch, locks, func(ctx context.Context) (operationErr error) {
		if err := a.DB.StartDirectoryMove(ctx, operationID, ch.rowID, src, requestedDestination, to, len(sources), time.Now().UTC().Format(time.RFC3339)); err != nil {
			return err
		}
		started = true
		lastPath := ""
		update := func(ctx context.Context, status, lastPath, detail string) error {
			return a.DB.UpdateDirectoryMove(ctx, operationID, status, lastPath, detail,
				moved, failed, remainingCount, time.Now().UTC().Format(time.RFC3339))
		}
		progress := directoryOperationProgress{ctx: ctx, update: update}
		defer progress.finalize(&operationErr, &lastPath)
		fail := func(err error) error {
			failed++
			return err
		}
		for i, source := range sources {
			if err := ctx.Err(); err != nil {
				return telegram.MapError(err)
			}
			lastPath = source
			if err := progress.persist(source, ""); err != nil {
				return err
			}
			row, found, err := a.DB.ActiveByPath(ctx, ch.rowID, source)
			if err != nil {
				return fail(apperr.Wrap(apperr.ErrDB, "lookup directory move source", err))
			}
			if !found {
				return fail(apperr.New(apperr.ErrRemoteNotFound, fmt.Sprintf("remote path %q disappeared during directory move", source)))
			}
			if err := a.fileRecord(ch.rowID, ch.tgID, row).Rename(ctx, destinations[i]); err != nil {
				return fail(err)
			}
			moved++
			remainingCount--
			if err := progress.persist(source, ""); err != nil {
				return err
			}
		}
		return a.moveLocalDirectoryNodes(ctx, ch.rowID, src, to)
	})
	if ae, ok := apperr.As(err); ok && started {
		details := map[string]any{}
		maps.Copy(details, ae.Details)
		details["operation_id"] = operationID
		details["from"] = src
		details["to"] = to
		details["moved"] = moved
		details["failed"] = failed
		details["remaining"] = remainingCount
		return ae.WithDetails(details)
	}
	return err
}
