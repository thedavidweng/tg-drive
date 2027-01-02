package mediaprobe

import (
	"context"
	"io"
	"os"
	"strings"

	"github.com/abema/go-mp4"
	"github.com/gravity-zero/mkvgo/mkv"
	mkvreader "github.com/gravity-zero/mkvgo/mkv/reader"
	"github.com/thedavidweng/tg-drive/core/telegram"
)

func probeVideo(ctx context.Context, path, ext string, res *Result) {
	var ok bool
	switch ext {
	case ".mp4", ".m4v", ".mov":
		ok = probeMP4(path, ext, res)
	case ".mkv", ".webm":
		ok = probeMKV(ctx, path, res)
	}
	if !ok {
		res.DeliveryKind = telegram.KindDocument
		res.SupportsStreaming = false
		res.Hints = append(res.Hints, "unparseable video container; falling back to lossless document")
		if thumb, _, src := findSiblingCover(path, false); len(thumb) > 0 {
			res.Thumb = thumb
			res.ThumbSource = src
		}
		return
	}
	res.DeliveryKind = telegram.KindVideo
	if thumb, cover, src := findSiblingCover(path, true); len(thumb) > 0 {
		res.Thumb = thumb
		res.ThumbSource = src
		res.VideoCover = cover
	}
}

func probeMP4(path, ext string, res *Result) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()

	var (
		hasMoov   bool
		hasMdat   bool
		faststart bool
		seenMdat  bool
		mvhdScale uint32
		mvhdDur   uint64
		width     int
		height    int
		codec     string
		inVideo   bool
		curW      int
		curH      int
		curCodec  string
		sawTrack  bool
	)

	_, err = mp4.ReadBoxStructure(f, func(h *mp4.ReadHandle) (any, error) {
		switch h.BoxInfo.Type {
		case mp4.BoxTypeMoov():
			hasMoov = true
			if !seenMdat {
				faststart = true
			}
			return h.Expand()
		case mp4.BoxTypeMdat():
			hasMdat = true
			seenMdat = true
			return nil, nil
		case mp4.BoxTypeTrak():
			inVideo = false
			curW, curH, curCodec = 0, 0, ""
			_, err := h.Expand()
			if inVideo && (curW > 0 || curH > 0 || curCodec != "") {
				sawTrack = true
				if width == 0 && height == 0 {
					width, height = curW, curH
				}
				if codec == "" {
					codec = curCodec
				}
			}
			return nil, err
		case mp4.BoxTypeMdia(), mp4.BoxTypeMinf(), mp4.BoxTypeStbl(), mp4.BoxTypeStsd():
			return h.Expand()
		case mp4.BoxTypeMvhd():
			box, _, err := h.ReadPayload()
			if err == nil {
				if mvhd, ok := box.(*mp4.Mvhd); ok {
					mvhdScale = mvhd.Timescale
					mvhdDur = mvhd.GetDuration()
				}
			}
			return nil, nil
		case mp4.BoxTypeTkhd():
			box, _, err := h.ReadPayload()
			if err == nil {
				if tkhd, ok := box.(*mp4.Tkhd); ok {
					w, h := int(tkhd.GetWidthInt()), int(tkhd.GetHeightInt())
					if w > 0 && h > 0 {
						curW, curH = w, h
					}
				}
			}
			return nil, nil
		case mp4.BoxTypeHdlr():
			box, _, err := h.ReadPayload()
			if err == nil {
				if hdlr, ok := box.(*mp4.Hdlr); ok && string(hdlr.HandlerType[:]) == "vide" {
					inVideo = true
				}
			}
			return nil, nil
		case mp4.BoxTypeAvc1(), mp4.BoxTypeHvc1(), mp4.BoxTypeHev1(), mp4.BoxTypeVp09(), mp4.BoxTypeAv01(), mp4.BoxTypeMp4v():
			inVideo = true
			if curCodec == "" {
				curCodec = mp4CodecName(h.BoxInfo.Type)
			}
			box, _, err := h.ReadPayload()
			if err == nil {
				if vse, ok := box.(*mp4.VisualSampleEntry); ok && curW == 0 && curH == 0 {
					curW, curH = int(vse.Width), int(vse.Height)
				}
			}
			return nil, nil
		}
		return nil, nil
	})
	if err != nil && !hasMoov {
		return false
	}
	if !hasMoov || (!sawTrack && width == 0 && height == 0 && mvhdDur == 0) {
		return false
	}

	if _, serr := f.Seek(0, io.SeekStart); serr == nil {
		if info, perr := mp4.Probe(f); perr == nil && info != nil {
			if mvhdDur == 0 && info.Timescale > 0 && info.Duration > 0 {
				mvhdScale = info.Timescale
				mvhdDur = info.Duration
			}
		}
	}

	res.Width = width
	res.Height = height
	res.Codec = codec
	if mvhdScale > 0 && mvhdDur > 0 {
		res.DurationSeconds = float64(mvhdDur) / float64(mvhdScale)
	}
	if hasMdat {
		fs := faststart
		res.FastStart = &fs
		if (ext == ".mp4" || ext == ".m4v") && faststart {
			res.SupportsStreaming = true
		} else if ext == ".mp4" || ext == ".m4v" {
			res.Hints = append(res.Hints, "faststart: false (moov atom follows mdat; bytes preserved untouched)")
		}
	}
	return true
}

func mp4CodecName(bt mp4.BoxType) string {
	switch bt {
	case mp4.BoxTypeAvc1():
		return "h264"
	case mp4.BoxTypeHvc1(), mp4.BoxTypeHev1():
		return "hevc"
	case mp4.BoxTypeVp09():
		return "vp9"
	case mp4.BoxTypeAv01():
		return "av1"
	case mp4.BoxTypeMp4v():
		return "mpeg4"
	default:
		return strings.TrimSpace(bt.String())
	}
}

func probeMKV(ctx context.Context, path string, res *Result) bool {
	c, err := mkvreader.OpenMeta(ctx, path, mkvreader.WithoutTailScan())
	if err != nil || c == nil {
		return false
	}
	var vid *mkv.Track
	for i := range c.Tracks {
		if c.Tracks[i].Type == mkv.VideoTrack {
			vid = &c.Tracks[i]
			break
		}
	}
	if vid == nil {
		return false
	}
	if vid.Width != nil {
		res.Width = int(*vid.Width)
	}
	if vid.Height != nil {
		res.Height = int(*vid.Height)
	}
	if name := vid.FFprobeCodecName(); name != "" {
		res.Codec = name
	} else {
		res.Codec = vid.Codec
	}
	if c.DurationMs > 0 {
		res.DurationSeconds = float64(c.DurationMs) / 1000.0
	} else if c.Info.Duration > 0 {
		scale := c.Info.TimecodeScale
		if scale == 0 {
			scale = mkv.DefaultTimecodeScale
		}
		res.DurationSeconds = (c.Info.Duration * float64(scale)) / 1e9
	}
	res.SupportsStreaming = false
	return res.Width > 0 || res.Height > 0 || res.DurationSeconds > 0 || res.Codec != ""
}
