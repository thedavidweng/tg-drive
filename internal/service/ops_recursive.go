package service

import (
	"context"
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	apperr "github.com/thedavidweng/tg-drive/core/errors"
	"github.com/thedavidweng/tg-drive/core/fsmodel"
	"github.com/thedavidweng/tg-drive/core/ports"
)

// RecursiveUploadResult reports a directory upload. ChannelID accompanies
// InviteLink and is omitted with it.
type RecursiveUploadResult struct {
	Albums     []AlbumGroup `json:"albums"`
	ChannelID  string       `json:"channel_id,omitempty"`
	Errors     []string     `json:"errors"`
	Failed     int          `json:"failed"`
	InviteLink string       `json:"invite_link,omitempty"`
	Skipped    int          `json:"skipped"`
	Uploaded   int          `json:"uploaded"`
}

// UploadRecursive uploads a directory recursively. Files are published as
// native media groups with automatic pure-Go media probing (ADR 0063): each
// source directory's direct children group by media kind, split into
// consecutive groups of MaxMediaGroupMembers.
func (a *App) UploadRecursive(ctx context.Context, localDir, remoteDir string, policy ConflictPolicy, continueOnError, noHash, includeEmptyDirs bool, opts UploadOptions) (*RecursiveUploadResult, error) {
	return a.UploadRecursiveAs(ctx, localDir, remoteDir, policy, continueOnError, noHash, includeEmptyDirs, Presentation{}, opts)
}

// UploadRecursiveAs uploads a directory recursively with optional presentation
// overrides merged with auto-probed attributes.
func (a *App) UploadRecursiveAs(ctx context.Context, localDir, remoteDir string, policy ConflictPolicy, continueOnError, noHash, includeEmptyDirs bool, pres Presentation, opts UploadOptions) (*RecursiveUploadResult, error) {
	if err := opts.Validate(policy); err != nil {
		return nil, err
	}
	if err := pres.Validate(); err != nil {
		return nil, err
	}
	if includeEmptyDirs {
		return nil, apperr.New(apperr.ErrEmptyDirsUnsupported, "empty directories cannot be persisted to Telegram in V1")
	}
	// Trailing slashes are directory intent; the canonical form drops them.
	remoteDir, err := fsmodel.NormalizeCanonicalPath(strings.TrimRight(remoteDir, "/"))
	if err != nil {
		return nil, err
	}
	info, err := a.files().Stat(ctx, localDir)
	if err != nil {
		return nil, apperr.New(apperr.ErrLocalNotFound, fmt.Sprintf("local directory %q not found", localDir))
	}
	if !info.IsDir {
		return nil, apperr.New(apperr.ErrUsage, "recursive upload requires a directory source")
	}
	var files []string
	err = a.files().Walk(ctx, localDir, func(path string, info ports.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir {
			return nil
		}
		files = append(files, path)
		return nil
	})
	if err != nil {
		return nil, apperr.Wrap(apperr.ErrLocalNotFound, "walk local directory", err)
	}
	sort.Strings(files)

	ch, err := a.channel(ctx)
	if err != nil {
		return nil, err
	}
	ctx = ch.telegramContext(ctx)

	uploaded, skipped, failed := 0, 0, 0
	var errs []string
	albums := []AlbumGroup{}
	// Each source directory's children become one album batch.
	groups := map[string][]uploadMember{}
	order := []string{}
	for _, f := range files {
		dir := filepath.Dir(f)
		if _, ok := groups[dir]; !ok {
			order = append(order, dir)
		}
		rel, _ := filepath.Rel(localDir, f)
		dest := remoteDir
		if dest != "/" {
			dest += "/"
		}
		dest += filepath.ToSlash(rel)
		groups[dir] = append(groups[dir], uploadMember{localPath: f, dest: dest, pres: pres, humanCaption: opts.Caption})
	}
	sort.Strings(order)
	for _, dir := range order {
		if err := cancelled(ctx); err != nil {
			return nil, err
		}
		out, err := a.runUpload(ctx, uploadRun{members: groups[dir], policy: policy, noHash: noHash, album: true, lenient: continueOnError, opts: opts})
		if out != nil {
			skipped += len(out.skipped)
			failed += len(out.failures)
			for _, f := range out.failures {
				errs = append(errs, f.String())
			}
		}
		if err != nil {
			if stopsRun(ctx, err) {
				return nil, apperr.Cancelled()
			}
			failed++
			errs = append(errs, err.Error())
			if !continueOnError {
				return nil, err
			}
			continue
		}
		uploaded += len(out.sent)
		albums = append(albums, out.albums...)
	}

	data := &RecursiveUploadResult{Uploaded: uploaded, Skipped: skipped, Failed: failed, Errors: errs, Albums: albums}
	if link, err := a.TG.GetInviteLink(ctx, ch.tgID); err == nil && link != "" {
		data.InviteLink = link
		data.ChannelID = fmt.Sprintf("%d", ch.tgID)
	}
	return data, nil
}

// RecursiveDownloadResult reports a directory download.
type RecursiveDownloadResult struct {
	Downloaded int      `json:"downloaded"`
	Errors     []string `json:"errors"`
	Failed     int      `json:"failed"`
	Local      string   `json:"local"`
	Path       string   `json:"path"`
	Skipped    int      `json:"skipped"`
}

// DownloadRecursive downloads a directory tree and reports per-file results.
func (a *App) DownloadRecursive(ctx context.Context, remotePath, localDir string, policy ConflictPolicy, continueOnError bool, opts DownloadOptions) (*RecursiveDownloadResult, error) {
	st := &downloadStats{}
	if err := a.downloadRecursive(ctx, remotePath, localDir, policy, continueOnError, opts, st); err != nil {
		return nil, err
	}
	return &RecursiveDownloadResult{
		Downloaded: st.downloaded,
		Errors:     st.errors,
		Failed:     st.failed,
		Local:      localDir,
		Path:       remotePath,
		Skipped:    st.skipped,
	}, nil
}

type downloadStats struct {
	downloaded int
	skipped    int
	failed     int
	errors     []string
}

func (a *App) downloadRecursive(ctx context.Context, remotePath, localDir string, policy ConflictPolicy, continueOnError bool, opts DownloadOptions, st *downloadStats) error {
	entries, err := a.ListDir(ctx, remotePath)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if err := cancelled(ctx); err != nil {
			return err
		}
		localPath := filepath.Join(localDir, e.Name)
		if e.Type == "dir" {
			if err := a.files().MkdirAll(ctx, localPath, 0o755); err != nil {
				st.failed++
				st.errors = append(st.errors, err.Error())
				if !continueOnError {
					return err
				}
				continue
			}
			if err := a.downloadRecursive(ctx, e.Path, localPath, policy, continueOnError, opts, st); err != nil && (!continueOnError || stopsRun(ctx, err)) {
				return err
			}
			continue
		}
		res, err := a.DownloadFile(ctx, e.Path, localPath, policy, opts)
		if err != nil {
			if stopsRun(ctx, err) {
				return apperr.Cancelled()
			}
			st.failed++
			st.errors = append(st.errors, err.Error())
			if !continueOnError {
				return err
			}
			continue
		}
		if res.Skipped {
			st.skipped++
			continue
		}
		st.downloaded++
	}
	return nil
}
