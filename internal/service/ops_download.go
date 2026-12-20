package service

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/thedavidweng/tg-drive/adapters/native/sqlitestore"
	apperr "github.com/thedavidweng/tg-drive/core/errors"
	"github.com/thedavidweng/tg-drive/core/fsmodel"
	"github.com/thedavidweng/tg-drive/core/manifest"
	"github.com/thedavidweng/tg-drive/core/ports"
	"github.com/thedavidweng/tg-drive/core/telegram"
	"lukechampine.com/blake3"
)

// DownloadResult reports what DownloadFile actually did.
type DownloadResult struct {
	Path    string `json:"path"`    // remote canonical path
	Dest    string `json:"local"`   // local destination actually written
	Size    int64  `json:"size"`    // remote size in bytes
	Skipped bool   `json:"skipped"` // destination existed and --skip-existing was set
}

// DownloadOptions are one download call's own settings. The zero value
// reports nothing.
type DownloadOptions struct {
	// Observer receives this call's stages, byte progress, and per-file
	// results.
	Observer Observer
	// Resume counts a destination that already holds the remote file's
	// content (same size and indexed blake3 hash) as done, skipped, instead
	// of a conflict. Without an indexed hash, or for a native photo whose
	// served bytes never match the index, the conflict policy applies as
	// before. A retried download
	// sets it, so the files its earlier run landed do not stop the re-run.
	Resume bool
}

// DownloadFile downloads a remote file to local path, streaming through a
// temp file and verifying size/hash before the atomic rename.
func (a *App) DownloadFile(ctx context.Context, remotePath, localDest string, policy ConflictPolicy, opts DownloadOptions) (*DownloadResult, error) {
	p, err := fsmodel.NormalizeCanonicalPath(remotePath)
	if err != nil {
		return nil, err
	}
	ch, err := a.channel(ctx)
	if err != nil {
		return nil, err
	}
	ctx = ch.telegramContext(ctx)
	row, found, err := a.DB.ActiveByPath(ctx, ch.rowID, p)
	if err != nil {
		return nil, apperr.Wrap(apperr.ErrDB, "lookup file", err)
	}
	if !found {
		return nil, apperr.New(apperr.ErrRemoteNotFound, fmt.Sprintf("remote path %q not found", p))
	}
	obs := opts.Observer
	it := Item{Source: localDest, Path: p}
	res, err := a.downloadRow(ctx, ch, row, &it, policy, opts.Resume, obs)
	switch {
	case err != nil:
		obs.done(it, err)
	case res.Skipped:
		obs.item(ItemResult{Item: it, Status: ItemSkipped})
	default:
		obs.done(it, nil)
	}
	return res, err
}

// downloadRow downloads one resolved active row to it.Source, which it
// rewrites to the local file the download actually targets.
func (a *App) downloadRow(ctx context.Context, ch *channelContext, row sqlitestore.FileRow, it *Item, policy ConflictPolicy, resume bool, obs Observer) (*DownloadResult, error) {
	p := it.Path
	if !row.MessageID.Valid {
		return nil, apperr.New(apperr.ErrDB, fmt.Sprintf("lookup file: active row for %q has no message", p))
	}
	messageID, size, hash := int(row.MessageID.Int64), row.Size.Int64, row.ContentHash.String
	localDest := it.Source
	// cp convention: a destination that ends with a separator or names an
	// existing directory keeps the remote file's basename.
	if strings.HasSuffix(localDest, "/") || strings.HasSuffix(localDest, string(os.PathSeparator)) {
		localDest = filepath.Join(localDest, fsmodel.BaseName(p))
	} else if info, err := a.files().Stat(ctx, localDest); err == nil && info.IsDir {
		localDest = filepath.Join(localDest, fsmodel.BaseName(p))
	}
	it.Source = localDest
	if _, err := a.files().Stat(ctx, localDest); err == nil {
		if resume && a.localHolds(ctx, localDest, size, hash) {
			return &DownloadResult{Path: p, Dest: localDest, Size: size, Skipped: true}, nil
		}
		switch policy {
		case ConflictSkip:
			return &DownloadResult{Path: p, Dest: localDest, Size: size, Skipped: true}, nil
		case ConflictReplace:
		case ConflictRename:
			localDest = autoRenameLocal(ctx, a.files(), localDest)
			it.Source = localDest
		default:
			return nil, apperr.New(apperr.ErrLocalPathExists,
				fmt.Sprintf("local file %q already exists (use --replace, --skip-existing, or --auto-rename)", localDest))
		}
	}
	if err := a.files().MkdirAll(ctx, filepath.Dir(localDest), 0o755); err != nil {
		return nil, err
	}
	obs.stage(*it, StageDownloading)
	tmp, f, err := a.files().CreateTemp(ctx, localDest)
	if err != nil {
		return nil, err
	}
	hashEnabled := hash != "" && a.Cfg.Hash.Enabled && strings.HasPrefix(hash, "blake3:")
	progress := &progressWriter{obs: obs, item: *it, total: size}
	writers := []io.Writer{f}
	var h *blake3.Hasher
	if hashEnabled {
		h = blake3.New(32, nil)
		writers = append(writers, h)
	}
	nativePhoto, err := a.downloadTo(ctx, ch.tgID, messageID, io.MultiWriter(append(writers, progress)...), progress)
	if err != nil {
		_ = f.Close()
		_ = a.files().Remove(ctx, tmp)
		return nil, telegram.MapError(err)
	}
	if err := f.Close(); err != nil {
		_ = a.files().Remove(ctx, tmp)
		return nil, err
	}
	// Native photos are Telegram's own recompressed representations: the
	// stored size/hash describe the original upload bytes, which the platform
	// never serves back (docs/integration-notes.md). Documents and attributed
	// videos keep strict verification because their bytes are untouched.
	if !nativePhoto {
		if size > 0 {
			info, err := a.files().Stat(ctx, tmp)
			if err != nil {
				_ = a.files().Remove(ctx, tmp)
				return nil, err
			}
			if info.Size != size {
				_ = a.files().Remove(ctx, tmp)
				return nil, apperr.New(apperr.ErrTelegramRPC, "size mismatch")
			}
		}
		if hashEnabled {
			got := "blake3:" + hex.EncodeToString(h.Sum(nil))
			if got != hash {
				_ = a.files().Remove(ctx, tmp)
				return nil, apperr.New(apperr.ErrTelegramRPC, "content hash mismatch")
			}
		}
	}
	if err := a.files().Rename(ctx, tmp, localDest); err != nil {
		_ = a.files().Remove(ctx, tmp)
		return nil, err
	}
	return &DownloadResult{Path: p, Dest: localDest, Size: size}, nil
}

var localCopyBuffers = sync.Pool{New: func() any {
	buf := make([]byte, 128*1024)
	return &buf
}}

// localHolds reports whether the local file at path provably has the
// content a download would write: the indexed size and the indexed blake3
// hash. A size match alone proves nothing, so without a hash it reports
// false and the caller's conflict policy decides.
func (a *App) localHolds(ctx context.Context, path string, size int64, hash string) bool {
	info, err := a.files().Stat(ctx, path)
	if err != nil || info.IsDir || size <= 0 || info.Size != size || !strings.HasPrefix(hash, "blake3:") {
		return false
	}
	f, err := a.files().Open(ctx, path)
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()
	h := blake3.New(32, nil)
	buf := localCopyBuffers.Get().(*[]byte)
	_, copyErr := io.CopyBuffer(h, f, *buf)
	localCopyBuffers.Put(buf)
	if copyErr != nil {
		return false
	}
	return "blake3:"+hex.EncodeToString(h.Sum(nil)) == hash
}

// downloadTo streams the message's downloadable body. It reports whether the
// message is a native photo: Telegram serves its own recompressed
// representation for photos, so the stored size/hash of the original bytes
// cannot hold for what comes back, and progress has no known total.
func (a *App) downloadTo(ctx context.Context, tgChID int64, messageID int, w io.Writer, progress *progressWriter) (bool, error) {
	nativePhoto := false
	if msg, err := a.TG.GetMessage(ctx, tgChID, messageID); err == nil {
		if msg.Kind == telegram.KindText || (msg.MIME == "text/plain" && len(msg.Data) == 0 && msg.FileName == "") {
			body := msg.Text
			if body == "" {
				body = msg.Caption
			}
			_, err := w.Write([]byte(manifest.SplitHumanAndMachine(body)))
			return false, err
		}
		nativePhoto = msg.Kind == telegram.KindPhoto
	}
	if nativePhoto {
		progress.total = 0
	}
	err := a.TG.DownloadMedia(ctx, tgChID, messageID, w)
	return nativePhoto, err
}

func autoRenameLocal(ctx context.Context, files ports.FileSystem, path string) string {
	dir := filepath.Dir(path)
	base := filepath.Base(path)
	for i := 1; i < 1000; i++ {
		candidate := filepath.Join(dir, fsmodel.ConflictRenameCandidate(base, i))
		if _, err := files.Stat(ctx, candidate); errors.Is(err, fs.ErrNotExist) {
			return candidate
		}
	}
	return path
}
