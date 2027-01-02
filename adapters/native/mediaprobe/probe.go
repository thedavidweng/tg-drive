package mediaprobe

import (
	"context"
	"encoding/binary"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"mime"
	"os"
	"path/filepath"
	"strings"

	apperr "github.com/thedavidweng/tg-drive/core/errors"
	"github.com/thedavidweng/tg-drive/core/telegram"
)

const (
	MaxThumbDimension         = 320
	MaxThumbBytes             = 200 * 1024
	MaxVideoCoverDimension    = 1280
	MaxTelegramPhotoBytes     = 10 * 1024 * 1024
	MaxTelegramPhotoDimSum    = 10000
	MaxTelegramPhotoRatio     = 20
	maxEmbeddedImageReadBytes = 20 * 1024 * 1024
)

type AssetClass string

const (
	ClassDocument AssetClass = "document"
	ClassVideo    AssetClass = "video"
	ClassAudio    AssetClass = "audio"
	ClassBook     AssetClass = "book"
	ClassPhoto    AssetClass = "photo"
)

type Profile string

const (
	ProfileRaw    Profile = "raw"
	ProfileBooks  Profile = "books"
	ProfileMusic  Profile = "music"
	ProfileVideo  Profile = "video"
	ProfilePhotos Profile = "photos"
)

func ParseProfile(s string) (Profile, error) {
	switch Profile(strings.ToLower(strings.TrimSpace(s))) {
	case "", ProfileRaw:
		return ProfileRaw, nil
	case ProfileBooks:
		return ProfileBooks, nil
	case ProfileMusic:
		return ProfileMusic, nil
	case ProfileVideo:
		return ProfileVideo, nil
	case ProfilePhotos:
		return ProfilePhotos, nil
	default:
		return "", apperr.New(apperr.ErrUsage, fmt.Sprintf("unknown profile %q (want raw, books, music, video, or photos)", s))
	}
}

type Options struct {
	Profile         Profile
	WantNativePhoto bool
}

type Result struct {
	Source            string
	Size              int64
	MIME              string
	Class             AssetClass
	DeliveryKind      string
	SupportsStreaming bool
	Width             int
	Height            int
	DurationSeconds   float64
	Codec             string
	FastStart         *bool
	Title             string
	Performer         string
	Album             string
	Thumb             []byte
	ThumbSource       string
	VideoCover        []byte
	Hints             []string
}

func Probe(ctx context.Context, path string, opts Options) (*Result, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	ext := strings.ToLower(filepath.Ext(path))
	res := &Result{
		Source:       path,
		Size:         info.Size(),
		MIME:         detectMIME(ext),
		Class:        classifyExt(ext),
		DeliveryKind: telegram.KindDocument,
		Hints:        []string{},
	}

	switch res.Class {
	case ClassVideo:
		probeVideo(ctx, path, ext, res)
	case ClassAudio:
		probeAudio(ctx, path, ext, res)
	case ClassBook:
		probeBook(path, ext, res)
	case ClassPhoto:
		probePhoto(path, ext, opts.WantNativePhoto, res)
	}
	return res, nil
}

func classifyExt(ext string) AssetClass {
	switch ext {
	case ".mp4", ".mkv", ".mov", ".m4v", ".webm":
		return ClassVideo
	case ".mp3", ".m4a", ".flac", ".ogg", ".opus", ".wav":
		return ClassAudio
	case ".epub", ".cbz", ".pdf", ".mobi":
		return ClassBook
	case ".jpg", ".jpeg", ".png", ".webp", ".heic", ".arw", ".dng", ".raf", ".cr3":
		return ClassPhoto
	default:
		return ClassDocument
	}
}

func detectMIME(ext string) string {
	switch ext {
	case ".mp4", ".m4v":
		return "video/mp4"
	case ".mov":
		return "video/quicktime"
	case ".mkv":
		return "video/x-matroska"
	case ".webm":
		return "video/webm"
	case ".mp3":
		return "audio/mpeg"
	case ".m4a":
		return "audio/mp4"
	case ".flac":
		return "audio/flac"
	case ".ogg":
		return "audio/ogg"
	case ".opus":
		return "audio/opus"
	case ".wav":
		return "audio/wav"
	case ".epub":
		return "application/epub+zip"
	case ".cbz":
		return "application/vnd.comicbook+zip"
	case ".pdf":
		return "application/pdf"
	case ".mobi":
		return "application/x-mobipocket-ebook"
	case ".heic":
		return "image/heic"
	case ".webp":
		return "image/webp"
	case ".arw":
		return "image/x-sony-arw"
	case ".dng":
		return "image/x-adobe-dng"
	case ".raf":
		return "image/x-fuji-raf"
	case ".cr3":
		return "image/x-canon-cr3"
	}
	if mt := mime.TypeByExtension(ext); mt != "" {
		return mt
	}
	return "application/octet-stream"
}

func isUnsupportedNativePhotoExt(ext string) bool {
	switch ext {
	case ".arw", ".dng", ".raf", ".cr3", ".heic", ".webp":
		return true
	default:
		return false
	}
}

func probePhoto(path, ext string, wantNative bool, res *Result) {
	res.Codec = strings.TrimPrefix(ext, ".")
	if ext == ".webp" {
		if w, h, ok := readWebPDims(path); ok {
			res.Width, res.Height = w, h
		}
	} else if !isUnsupportedNativePhotoExt(ext) {
		if f, err := os.Open(path); err == nil {
			cfg, format, derr := image.DecodeConfig(f)
			_ = f.Close()
			if derr == nil && cfg.Width > 0 && cfg.Height > 0 {
				res.Width, res.Height = cfg.Width, cfg.Height
				if format != "" {
					res.Codec = format
				}
			}
		}
	}

	if wantNative {
		if reason := nativePhotoLimitReason(ext, res.Size, res.Width, res.Height); reason == "" {
			res.DeliveryKind = telegram.KindPhoto
			return
		} else {
			res.Hints = append(res.Hints, reason)
		}
	}

	res.DeliveryKind = telegram.KindDocument
	if !isUnsupportedNativePhotoExt(ext) {
		if thumb, err := encodeThumbFromFile(path); err == nil && len(thumb) > 0 {
			res.Thumb = thumb
			res.ThumbSource = "self"
			return
		}
	}
	if thumb, _, src := findSiblingCover(path, false); len(thumb) > 0 {
		res.Thumb = thumb
		res.ThumbSource = src
	}
}

func nativePhotoLimitReason(ext string, size int64, w, h int) string {
	if isUnsupportedNativePhotoExt(ext) {
		return fmt.Sprintf("photo format %s unsupported for Telegram native photo; using lossless document", ext)
	}
	if size > MaxTelegramPhotoBytes {
		return fmt.Sprintf("photo size %d bytes exceeds 10 MiB Telegram photo limit; using lossless document", size)
	}
	if w > 0 && h > 0 {
		if w+h > MaxTelegramPhotoDimSum {
			return fmt.Sprintf("photo dimensions %dx%d exceed width+height<=10000 limit; using lossless document", w, h)
		}
		lo, hi := min(w, h), max(w, h)
		if hi > lo*MaxTelegramPhotoRatio {
			return fmt.Sprintf("photo aspect ratio %d:%d exceeds 20:1 Telegram photo limit; using lossless document", hi, lo)
		}
	}
	return ""
}

func readWebPDims(path string) (int, int, bool) {
	f, err := os.Open(path)
	if err != nil {
		return 0, 0, false
	}
	defer func() { _ = f.Close() }()
	var hdr [30]byte
	if _, err := io.ReadFull(f, hdr[:]); err != nil {
		return 0, 0, false
	}
	if string(hdr[0:4]) != "RIFF" || string(hdr[8:12]) != "WEBP" {
		return 0, 0, false
	}
	switch string(hdr[12:16]) {
	case "VP8X":
		w := int(hdr[24]) | int(hdr[25])<<8 | int(hdr[26])<<16 + 1
		h := int(hdr[27]) | int(hdr[28])<<8 | int(hdr[29])<<16 + 1
		return w, h, w > 0 && h > 0
	case "VP8L":
		if hdr[20] != 0x2f {
			return 0, 0, false
		}
		bits := binary.LittleEndian.Uint32(hdr[21:25])
		w := int(bits&0x3FFF) + 1
		h := int((bits>>14)&0x3FFF) + 1
		return w, h, w > 0 && h > 0
	case "VP8 ":
		if hdr[23] != 0x9d || hdr[24] != 0x01 || hdr[25] != 0x2a {
			return 0, 0, false
		}
		w := int(binary.LittleEndian.Uint16(hdr[26:28]) & 0x3FFF)
		h := int(binary.LittleEndian.Uint16(hdr[28:30]) & 0x3FFF)
		return w, h, w > 0 && h > 0
	}
	return 0, 0, false
}
