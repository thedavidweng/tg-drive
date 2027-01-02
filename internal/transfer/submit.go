package transfer

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"

	apperr "github.com/thedavidweng/tg-drive/core/errors"
	"github.com/thedavidweng/tg-drive/internal/service"
)

// Upload asks for one local file to be uploaded, as service.App.UploadFileAs
// does.
type Upload struct {
	Source       string
	Dest         string
	Policy       service.ConflictPolicy
	NoHash       bool
	Presentation service.Presentation
	// Options are the upload call's own settings. Its Observer still sees
	// every report of the call.
	Options service.UploadOptions
}

// uploadOptions is how an upload's settings are stored for retrying it.
type uploadOptions struct {
	Policy            service.ConflictPolicy `json:"policy"`
	NoHash            bool                   `json:"no_hash"`
	Kind              string                 `json:"kind,omitempty"`
	DurationSeconds   float64                `json:"duration_seconds,omitempty"`
	Width             int                    `json:"width,omitempty"`
	Height            int                    `json:"height,omitempty"`
	SupportsStreaming bool                   `json:"supports_streaming,omitempty"`
	ThumbPath         string                 `json:"thumb_path,omitempty"`
	Threads           int                    `json:"threads,omitempty"`
	PartSizeKB        int                    `json:"part_size_kb,omitempty"`
	ConfirmReplace    bool                   `json:"confirm_replace,omitempty"`
	Caption           string                 `json:"caption,omitempty"`
	Profile           string                 `json:"profile,omitempty"`
	// Sources are an album upload's local files; a single-file upload keeps
	// its one source in the Transfer's Source.
	Sources []string `json:"sources,omitempty"`
	// ContinueOnError and IncludeEmptyDirs belong to recursive uploads.
	ContinueOnError  bool `json:"continue_on_error,omitempty"`
	IncludeEmptyDirs bool `json:"include_empty_dirs,omitempty"`
}

// marshalUploadOptions is the uploadOptions of one upload request.
func marshalUploadOptions(policy service.ConflictPolicy, noHash bool, pres service.Presentation, opts service.UploadOptions) uploadOptions {
	return uploadOptions{
		Policy: policy, NoHash: noHash,
		Kind: pres.Kind, DurationSeconds: pres.DurationSeconds, Width: pres.Width, Height: pres.Height,
		SupportsStreaming: pres.SupportsStreaming, ThumbPath: pres.ThumbPath,
		Threads: opts.Threads, PartSizeKB: opts.PartSizeKB, ConfirmReplace: opts.ConfirmReplace,
		Caption: opts.Caption, Profile: opts.Profile,
	}
}

// presentation is the stored upload's Presentation.
func (o uploadOptions) presentation() service.Presentation {
	return service.Presentation{
		Kind: o.Kind, DurationSeconds: o.DurationSeconds, Width: o.Width, Height: o.Height,
		SupportsStreaming: o.SupportsStreaming, ThumbPath: o.ThumbPath,
	}
}

// upload is the stored upload's call settings.
func (o uploadOptions) upload() service.UploadOptions {
	return service.UploadOptions{Threads: o.Threads, PartSizeKB: o.PartSizeKB, ConfirmReplace: o.ConfirmReplace, Caption: o.Caption, Profile: o.Profile}
}

// parseOptions reads a Transfer's stored options JSON.
func parseOptions[T any](options string) (T, error) {
	var o T
	if err := json.Unmarshal([]byte(options), &o); err != nil {
		return o, apperr.Wrap(apperr.ErrDB, "read transfer options", err)
	}
	return o, nil
}

// absPath makes p absolute, keeping p when it cannot be resolved.
func absPath(p string) string {
	abs, err := filepath.Abs(p)
	if err != nil {
		return p
	}
	return abs
}

func (m *Manager) uploadRunner(source, dest string, policy service.ConflictPolicy, noHash bool, pres service.Presentation, callOpts service.UploadOptions) func(context.Context, *tracker) (*service.UploadResult, error) {
	return func(ctx context.Context, tr *tracker) (*service.UploadResult, error) {
		opts := callOpts
		opts.Observer = tr.observe(opts.Observer)
		res, err := m.app.UploadFileAs(ctx, source, dest, policy, noHash, pres, opts)
		if err == nil {
			tr.landed(res.Path, res.Size, !res.Skipped)
		}
		return res, err
	}
}

func (m *Manager) albumUploadRunner(sources []string, dest string, policy service.ConflictPolicy, noHash bool, pres service.Presentation, callOpts service.UploadOptions) func(context.Context, *tracker) (*service.AlbumUploadResult, error) {
	return func(ctx context.Context, tr *tracker) (*service.AlbumUploadResult, error) {
		opts := callOpts
		opts.Observer = tr.observe(opts.Observer)
		return m.app.UploadFilesAs(ctx, sources, dest, policy, noHash, pres, opts)
	}
}

func (m *Manager) recursiveUploadRunner(source, dest string, policy service.ConflictPolicy, continueOnError, noHash, includeEmptyDirs bool, pres service.Presentation, callOpts service.UploadOptions) func(context.Context, *tracker) (*service.RecursiveUploadResult, error) {
	return func(ctx context.Context, tr *tracker) (*service.RecursiveUploadResult, error) {
		opts := callOpts
		opts.Observer = tr.observe(opts.Observer)
		return m.app.UploadRecursiveAs(ctx, source, dest, policy, continueOnError, noHash, includeEmptyDirs, pres, opts)
	}
}

func (m *Manager) downloadRunner(source, dest string, policy service.ConflictPolicy, callOpts service.DownloadOptions) func(context.Context, *tracker) (*service.DownloadResult, error) {
	return func(ctx context.Context, tr *tracker) (*service.DownloadResult, error) {
		opts := callOpts
		opts.Observer = tr.observe(opts.Observer)
		res, err := m.app.DownloadFile(ctx, source, dest, policy, opts)
		if err == nil {
			tr.landed(absPath(res.Dest), res.Size, !res.Skipped)
		}
		return res, err
	}
}

func (m *Manager) recursiveDownloadRunner(source, dest string, policy service.ConflictPolicy, continueOnError bool, callOpts service.DownloadOptions) func(context.Context, *tracker) (*service.RecursiveDownloadResult, error) {
	return func(ctx context.Context, tr *tracker) (*service.RecursiveDownloadResult, error) {
		opts := callOpts
		opts.Observer = tr.observe(opts.Observer)
		return m.app.DownloadRecursive(ctx, source, dest, policy, continueOnError, opts)
	}
}

// SubmitUpload records the upload as a queued Transfer and starts it. ctx
// bounds the Transfer's whole life: cancelling it cancels the Transfer,
// queued or running, which then ends cancelled, and Handle.Wait reports
// ERR_CANCELLED. Every failure of the upload itself ends the Transfer
// failed with the error the upload use case reports.
func (m *Manager) SubmitUpload(ctx context.Context, req Upload) (*Handle[*service.UploadResult], error) {
	ctx, channel := m.pinChannel(ctx)
	source := absPath(req.Source)
	var size int64
	if st, err := os.Stat(source); err == nil && st.Mode().IsRegular() {
		size = st.Size()
	}
	options, _ := json.Marshal(marshalUploadOptions(req.Policy, req.NoHash, req.Presentation, req.Options))
	t := Transfer{
		Kind: KindUpload, Channel: channel, Source: source, Dest: req.Dest,
		BytesTotal: size, ItemsTotal: 1,
	}
	return submit(ctx, m, t, string(options), m.uploadRunner(req.Source, req.Dest, req.Policy, req.NoHash, req.Presentation, req.Options))
}

// AlbumUpload asks for several local files to be uploaded as Telegram
// albums sharing one remote directory, as service.App.UploadFilesAs does.
// The whole call is one Transfer whose item counts track the member files.
type AlbumUpload struct {
	Sources []string
	// Dest is the remote directory as the command was given it.
	Dest         string
	Policy       service.ConflictPolicy
	NoHash       bool
	Presentation service.Presentation
	// Options are the upload call's own settings. Its Observer still sees
	// every report of the call.
	Options service.UploadOptions
}

// SubmitAlbumUpload records the album upload as a queued Transfer and
// starts it, under the same ctx contract as SubmitUpload. The Transfer's
// Source is empty: the sources are many, and the stored options list them.
func (m *Manager) SubmitAlbumUpload(ctx context.Context, req AlbumUpload) (*Handle[*service.AlbumUploadResult], error) {
	ctx, channel := m.pinChannel(ctx)
	stored := marshalUploadOptions(req.Policy, req.NoHash, req.Presentation, req.Options)
	stored.Sources = req.Sources
	options, _ := json.Marshal(stored)
	t := Transfer{
		Kind: KindAlbumUpload, Channel: channel, Dest: req.Dest,
		ItemsTotal: len(req.Sources),
	}
	return submit(ctx, m, t, string(options), m.albumUploadRunner(req.Sources, req.Dest, req.Policy, req.NoHash, req.Presentation, req.Options))
}

// RecursiveUpload asks for one local directory tree to be uploaded, as
// service.App.UploadRecursive does. The whole tree is one Transfer whose
// item counts track the files.
type RecursiveUpload struct {
	// Source is the local directory.
	Source string
	// Dest is the remote directory as the command was given it.
	Dest             string
	Policy           service.ConflictPolicy
	ContinueOnError  bool
	NoHash           bool
	IncludeEmptyDirs bool
	Presentation     service.Presentation
	// Options are the upload call's own settings. Its Observer still sees
	// every report of the call.
	Options service.UploadOptions
}

// SubmitRecursiveUpload records the recursive upload as a queued Transfer
// and starts it, under the same ctx contract as SubmitUpload. The walk
// discovers the files as it runs, so the Transfer's item total grows with
// each item reported.
func (m *Manager) SubmitRecursiveUpload(ctx context.Context, req RecursiveUpload) (*Handle[*service.RecursiveUploadResult], error) {
	ctx, channel := m.pinChannel(ctx)
	stored := marshalUploadOptions(req.Policy, req.NoHash, req.Presentation, req.Options)
	stored.ContinueOnError = req.ContinueOnError
	stored.IncludeEmptyDirs = req.IncludeEmptyDirs
	options, _ := json.Marshal(stored)
	t := Transfer{
		Kind: KindRecursiveUpload, Channel: channel, Source: absPath(req.Source), Dest: req.Dest,
	}
	return submit(ctx, m, t, string(options), m.recursiveUploadRunner(req.Source, req.Dest, req.Policy, req.ContinueOnError, req.NoHash, req.IncludeEmptyDirs, req.Presentation, req.Options))
}

// Download asks for one remote file to be downloaded, as
// service.App.DownloadFile does.
type Download struct {
	// Source is the remote path to download.
	Source string
	// Dest is the local destination as the command was given it.
	Dest   string
	Policy service.ConflictPolicy
	// Options are the download call's own settings. Its Observer still sees
	// every report of the call.
	Options service.DownloadOptions
}

// downloadOptions is how a download's settings are stored for retrying it.
type downloadOptions struct {
	Policy          service.ConflictPolicy `json:"policy"`
	ContinueOnError bool                   `json:"continue_on_error,omitempty"`
}

// SubmitDownload records the download as a queued Transfer and starts it,
// under the same ctx contract as SubmitUpload. The Transfer reports the
// downloading stage with byte progress; its Source is the remote path and
// Dest the local file, replaced by the path actually written once it
// completes.
func (m *Manager) SubmitDownload(ctx context.Context, req Download) (*Handle[*service.DownloadResult], error) {
	ctx, channel := m.pinChannel(ctx)
	options, _ := json.Marshal(downloadOptions{Policy: req.Policy})
	t := Transfer{
		Kind: KindDownload, Channel: channel, Source: req.Source, Dest: absPath(req.Dest),
		ItemsTotal: 1,
	}
	return submit(ctx, m, t, string(options), m.downloadRunner(req.Source, req.Dest, req.Policy, req.Options))
}

// RecursiveDownload asks for one remote directory tree to be downloaded, as
// service.App.DownloadRecursive does. The whole tree is one Transfer whose
// item counts track the files.
type RecursiveDownload struct {
	// Source is the remote directory.
	Source string
	// Dest is the local directory as the command was given it.
	Dest            string
	Policy          service.ConflictPolicy
	ContinueOnError bool
	// Options are the download call's own settings. Its Observer still sees
	// every report of the call.
	Options service.DownloadOptions
}

// SubmitRecursiveDownload records the recursive download as a queued
// Transfer and starts it, under the same ctx contract as SubmitUpload. The
// listing discovers the files as it runs, so the Transfer's item total
// grows with each item reported.
func (m *Manager) SubmitRecursiveDownload(ctx context.Context, req RecursiveDownload) (*Handle[*service.RecursiveDownloadResult], error) {
	ctx, channel := m.pinChannel(ctx)
	options, _ := json.Marshal(downloadOptions{Policy: req.Policy, ContinueOnError: req.ContinueOnError})
	t := Transfer{
		Kind: KindRecursiveDownload, Channel: channel, Source: req.Source, Dest: absPath(req.Dest),
	}
	return submit(ctx, m, t, string(options), m.recursiveDownloadRunner(req.Source, req.Dest, req.Policy, req.ContinueOnError, req.Options))
}
