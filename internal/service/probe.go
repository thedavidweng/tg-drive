package service

import (
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/thedavidweng/tg-drive/adapters/native/mediaprobe"
	apperr "github.com/thedavidweng/tg-drive/core/errors"
	"github.com/thedavidweng/tg-drive/core/manifest"
	"github.com/thedavidweng/tg-drive/core/telegram"
	"github.com/thedavidweng/tg-drive/internal/config"
)

const defaultMultipartSliceBytes = 1950 * 1024 * 1024

type resolvedPresentation struct {
	kind           string
	mime           string
	video          *telegram.VideoAttributes
	audio          *telegram.AudioAttributes
	thumb          []byte
	videoCover     []byte
	captionDetails manifest.CaptionDetails
	probe          *mediaprobe.Result
}

func resolvePresentation(ctx context.Context, localPath, displayName string, pres Presentation, opts UploadOptions) (*resolvedPresentation, error) {
	prof, err := mediaprobe.ParseProfile(opts.Profile)
	if err != nil {
		return nil, err
	}
	wantNativePhoto := pres.Kind == telegram.KindPhoto ||
		(pres.Kind == telegram.KindNone && prof == mediaprobe.ProfilePhotos && opts.LosslessPhoto != nil && !*opts.LosslessPhoto)

	pr, err := mediaprobe.Probe(ctx, localPath, mediaprobe.Options{
		Profile:         prof,
		WantNativePhoto: wantNativePhoto,
	})
	if err != nil {
		// Fall back cleanly if probing cannot stat/open; source validation runs separately.
		pr = &mediaprobe.Result{
			Source:       localPath,
			MIME:         detectMIME(localPath),
			Class:        mediaprobe.ClassDocument,
			DeliveryKind: telegram.KindDocument,
			Hints:        []string{},
		}
	}

	out := &resolvedPresentation{
		kind:  pr.DeliveryKind,
		mime:  pr.MIME,
		probe: pr,
	}

	// Merge explicit CLI/caller overrides on top of probed results.
	switch pres.Kind {
	case telegram.KindDocument:
		out.kind = telegram.KindDocument
	case telegram.KindPhoto:
		if pr.Class == mediaprobe.ClassPhoto && pr.DeliveryKind == telegram.KindDocument {
			// Photo limit violation or RAW/unsupported format degrades to lossless document.
			out.kind = telegram.KindDocument
		} else {
			out.kind = telegram.KindPhoto
		}
	case telegram.KindVideo:
		out.kind = telegram.KindVideo
	case telegram.KindAudio:
		out.kind = telegram.KindAudio
	}

	switch out.kind {
	case telegram.KindVideo:
		va := &telegram.VideoAttributes{
			DurationSeconds:   pr.DurationSeconds,
			Width:             pr.Width,
			Height:            pr.Height,
			SupportsStreaming: pr.SupportsStreaming,
		}
		if pres.DurationSeconds > 0 {
			va.DurationSeconds = pres.DurationSeconds
		}
		if pres.Width > 0 {
			va.Width = pres.Width
		}
		if pres.Height > 0 {
			va.Height = pres.Height
		}
		if pres.SupportsStreaming {
			va.SupportsStreaming = true
		}
		out.video = va
		out.thumb = pr.Thumb
		out.videoCover = pr.VideoCover
	case telegram.KindAudio:
		dur := int(math.Round(pr.DurationSeconds))
		if pres.DurationSeconds > 0 {
			dur = int(math.Round(pres.DurationSeconds))
		}
		title := pr.Title
		if title == "" {
			title = strings.TrimSuffix(displayName, filepath.Ext(displayName))
		}
		out.audio = &telegram.AudioAttributes{
			DurationSeconds: dur,
			Title:           title,
			Performer:       pr.Performer,
		}
		out.thumb = pr.Thumb
	case telegram.KindDocument:
		out.thumb = pr.Thumb
	}

	out.captionDetails = buildCaptionDetails(displayName, pr, out.kind, 1)
	return out, nil
}

func buildCaptionDetails(displayName string, pr *mediaprobe.Result, effectiveKind string, partCount int) manifest.CaptionDetails {
	if pr == nil {
		return manifest.CaptionDetails{}
	}
	if pr.Class == mediaprobe.ClassDocument {
		if partCount <= 1 {
			return manifest.CaptionDetails{}
		}
		return manifest.CaptionDetails{
			Title:       displayName,
			PartCount:   partCount,
			Specs:       []string{formatHumanBytes(pr.Size)},
			RestoreHint: fmt.Sprintf("Restore: cat %s.part* > %s", displayName, displayName),
		}
	}

	stem := strings.TrimSuffix(displayName, filepath.Ext(displayName))
	details := manifest.CaptionDetails{PartCount: partCount}
	if partCount > 1 {
		details.RestoreHint = fmt.Sprintf("Restore: cat %s.part* > %s", displayName, displayName)
	}

	var specParts []string
	switch pr.Class {
	case mediaprobe.ClassVideo:
		if effectiveKind == telegram.KindVideo {
			if stem != "" {
				details.Title = stem
			} else {
				details.Title = displayName
			}
			if q := videoQualityBadge(pr.Height); q != "" {
				details.Qualifiers = append(details.Qualifiers, q)
			}
			if pr.Width > 0 && pr.Height > 0 {
				specParts = append(specParts, fmt.Sprintf("%dx%d", pr.Width, pr.Height))
			}
			if d := formatHumanDuration(pr.DurationSeconds); d != "" {
				specParts = append(specParts, d)
			}
			if pr.Codec != "" {
				specParts = append(specParts, pr.Codec)
			}
		} else {
			// Degraded/corrupt video keeps original display name with size spec.
			return manifest.CaptionDetails{}
		}
	case mediaprobe.ClassAudio:
		if effectiveKind == telegram.KindAudio {
			switch {
			case pr.Performer != "" && pr.Title != "":
				details.Title = pr.Performer + " - " + pr.Title
			case pr.Title != "":
				details.Title = pr.Title
			default:
				details.Title = stem
			}
			if d := formatHumanDuration(pr.DurationSeconds); d != "" {
				specParts = append(specParts, d)
			}
			if pr.Codec != "" {
				specParts = append(specParts, pr.Codec)
			}
			if pr.Album != "" {
				specParts = append(specParts, pr.Album)
			}
		} else {
			return manifest.CaptionDetails{}
		}
	case mediaprobe.ClassBook:
		if pr.Title != "" {
			details.Title = pr.Title
		} else {
			details.Title = displayName
		}
		if pr.Codec != "" {
			specParts = append(specParts, pr.Codec)
		}
		if pr.Performer != "" {
			specParts = append(specParts, pr.Performer)
		}
	case mediaprobe.ClassPhoto:
		details.Title = displayName
		if pr.Width > 0 && pr.Height > 0 {
			specParts = append(specParts, fmt.Sprintf("%dx%d", pr.Width, pr.Height))
		}
		if pr.Codec != "" {
			specParts = append(specParts, pr.Codec)
		}
	}

	if pr.Size > 0 {
		specParts = append(specParts, formatHumanBytes(pr.Size))
	}
	if len(specParts) > 0 {
		details.Specs = []string{strings.Join(specParts, " · ")}
	}
	return details
}

func videoQualityBadge(height int) string {
	switch {
	case height >= 2160:
		return "2160p"
	case height >= 1440:
		return "1440p"
	case height >= 1080:
		return "1080p"
	case height >= 720:
		return "720p"
	case height >= 480:
		return "480p"
	default:
		return ""
	}
}

func formatHumanDuration(sec float64) string {
	total := int(math.Round(sec))
	if total <= 0 {
		return ""
	}
	h := total / 3600
	m := (total % 3600) / 60
	s := total % 60
	switch {
	case h > 0 && m > 0:
		return fmt.Sprintf("%dh%dm", h, m)
	case h > 0:
		return fmt.Sprintf("%dh", h)
	case m > 0 && s > 0:
		return fmt.Sprintf("%dm%02ds", m, s)
	case m > 0:
		return fmt.Sprintf("%dm", m)
	default:
		return fmt.Sprintf("%ds", s)
	}
}

func formatHumanBytes(b int64) string {
	const (
		kib = 1024
		mib = 1024 * kib
		gib = 1024 * mib
	)
	switch {
	case b >= gib:
		return fmt.Sprintf("%.1f GiB", float64(b)/float64(gib))
	case b >= mib:
		return fmt.Sprintf("%.1f MiB", float64(b)/float64(mib))
	case b >= kib:
		return fmt.Sprintf("%.1f KiB", float64(b)/float64(kib))
	default:
		return fmt.Sprintf("%d B", b)
	}
}

// ProbeOptions configures an offline td probe run.
type ProbeOptions struct {
	Profile       string
	Recursive     bool
	Hash          bool
	LosslessPhoto bool
	ConfigPath    string
}

type ProbeReport struct {
	Profile string      `json:"profile"`
	Items   []ProbeItem `json:"items"`
}

type ProbeItem struct {
	Source         string              `json:"source"`
	Kind           string              `json:"kind"`
	MIME           string              `json:"mime,omitempty"`
	Size           int64               `json:"size"`
	Hash           string              `json:"hash,omitempty"`
	Delivery       ProbeDelivery       `json:"delivery"`
	Metadata       ProbeMetadata       `json:"metadata"`
	CaptionPreview ProbeCaptionPreview `json:"caption_preview"`
	Hints          []string            `json:"hints"`
}

type ProbeDelivery struct {
	As                string `json:"as"`
	SupportsStreaming bool   `json:"supports_streaming"`
	PartCount         int    `json:"part_count"`
	Carrier           string `json:"carrier"`
	ThumbSource       string `json:"thumb_source,omitempty"`
	ThumbBytes        int    `json:"thumb_bytes,omitempty"`
	VideoCover        bool   `json:"video_cover,omitempty"`
}

type ProbeMetadata struct {
	Width           int     `json:"width,omitempty"`
	Height          int     `json:"height,omitempty"`
	DurationSeconds float64 `json:"duration_seconds,omitempty"`
	Codec           string  `json:"codec,omitempty"`
	FastStart       *bool   `json:"faststart,omitempty"`
	Title           string  `json:"title,omitempty"`
	Performer       string  `json:"performer,omitempty"`
	Album           string  `json:"album,omitempty"`
}

type ProbeCaptionPreview struct {
	Visible    string `json:"visible"`
	Collapsed  string `json:"collapsed,omitempty"`
	UTF16Units int    `json:"utf16_units"`
}

// ProbeLocal inspects local files completely offline without touching SQLite
// or Telegram.
func ProbeLocal(ctx context.Context, sources []string, opts ProbeOptions) (*ProbeReport, error) {
	if len(sources) == 0 {
		return nil, apperr.New(apperr.ErrUsage, "at least one local path is required")
	}
	prof, err := mediaprobe.ParseProfile(opts.Profile)
	if err != nil {
		return nil, err
	}
	cfg := config.Defaults()
	if loaded, _, lerr := config.Load(config.Overrides{ConfigPath: opts.ConfigPath}); lerr == nil {
		cfg = loaded
	}

	var files []string
	for _, src := range sources {
		info, err := os.Stat(src)
		if err != nil {
			return nil, apperr.New(apperr.ErrLocalNotFound, fmt.Sprintf("local path %q not found", src))
		}
		if info.IsDir() {
			if !opts.Recursive {
				return nil, apperr.New(apperr.ErrUsage, fmt.Sprintf("%q is a directory; pass --recursive to probe directories", src))
			}
			var walked []string
			werr := filepath.WalkDir(src, func(p string, d os.DirEntry, err error) error {
				if err != nil {
					return err
				}
				if d.IsDir() {
					return nil
				}
				walked = append(walked, p)
				return nil
			})
			if werr != nil {
				return nil, apperr.Wrap(apperr.ErrLocalNotFound, "walk local directory", werr)
			}
			sort.Strings(walked)
			files = append(files, walked...)
			continue
		}
		files = append(files, src)
	}

	wantNativePhoto := prof == mediaprobe.ProfilePhotos && !opts.LosslessPhoto
	uploadLimit := cfg.Limits.FreeUploadBytes
	if uploadLimit <= 0 {
		uploadLimit = 2097152000
	}

	report := &ProbeReport{
		Profile: string(prof),
		Items:   make([]ProbeItem, 0, len(files)),
	}
	for _, path := range files {
		if err := cancelled(ctx); err != nil {
			return nil, err
		}
		pr, err := mediaprobe.Probe(ctx, path, mediaprobe.Options{
			Profile:         prof,
			WantNativePhoto: wantNativePhoto,
		})
		if err != nil {
			return nil, apperr.Wrap(apperr.ErrLocalNotFound, "probe "+path, err)
		}
		partCount := 1
		if pr.Size > uploadLimit {
			partCount = int((pr.Size + defaultMultipartSliceBytes - 1) / defaultMultipartSliceBytes)
		}
		displayName := filepath.Base(path)
		details := buildCaptionDetails(displayName, pr, pr.DeliveryKind, partCount)
		capRes, capErr := manifest.RenderRichCaption(
			manifest.FileMeta{DisplayName: displayName, Size: pr.Size, MIME: pr.MIME},
			"",
			details,
			cfg.Caption.SafeMediaCaptionUTF16Units,
			cfg.Caption.MarginUTF16Units,
		)
		if capErr != nil {
			capRes = manifest.CaptionResult{
				Caption:    displayName,
				Visible:    displayName,
				UTF16Units: manifest.UTF16Units(displayName),
			}
		}

		item := ProbeItem{
			Source: path,
			Kind:   string(pr.Class),
			MIME:   pr.MIME,
			Size:   pr.Size,
			Delivery: ProbeDelivery{
				As:                pr.DeliveryKind,
				SupportsStreaming: pr.SupportsStreaming,
				PartCount:         partCount,
				Carrier:           "channel",
				ThumbSource:       pr.ThumbSource,
				ThumbBytes:        len(pr.Thumb),
				VideoCover:        len(pr.VideoCover) > 0,
			},
			Metadata: ProbeMetadata{
				Width:           pr.Width,
				Height:          pr.Height,
				DurationSeconds: pr.DurationSeconds,
				Codec:           pr.Codec,
				FastStart:       pr.FastStart,
				Title:           pr.Title,
				Performer:       pr.Performer,
				Album:           pr.Album,
			},
			CaptionPreview: ProbeCaptionPreview{
				Visible:    capRes.Visible,
				Collapsed:  capRes.Collapsed,
				UTF16Units: capRes.UTF16Units,
			},
			Hints: pr.Hints,
		}
		if opts.Hash {
			f, oerr := os.Open(path)
			if oerr != nil {
				return nil, apperr.Wrap(apperr.ErrLocalNotFound, "hash "+path, oerr)
			}
			h, herr := computeHash(contextReader{ctx: ctx, r: f}, true)
			_ = f.Close()
			if herr != nil {
				return nil, apperr.Wrap(apperr.ErrLocalNotFound, "hash "+path, herr)
			}
			item.Hash = h
		}
		report.Items = append(report.Items, item)
	}
	return report, nil
}
