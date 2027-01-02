package mediaprobe

import (
	"context"
	"encoding/binary"
	"io"
	"os"
	"strings"

	"github.com/simonhull/audiometa"
	"github.com/thedavidweng/tg-drive/core/telegram"
)

func probeAudio(ctx context.Context, path, ext string, res *Result) {
	if ext == ".wav" {
		if !probeWAV(path, res) {
			res.DeliveryKind = telegram.KindDocument
			res.Hints = append(res.Hints, "unparseable wav header; falling back to lossless document")
			return
		}
		res.DeliveryKind = telegram.KindAudio
		if thumb, _, src := findSiblingCover(path, false); len(thumb) > 0 {
			res.Thumb = thumb
			res.ThumbSource = src
		}
		return
	}

	f, err := audiometa.OpenContext(ctx, path, audiometa.WithMaxArtworkSize(maxEmbeddedImageReadBytes))
	if err != nil {
		res.DeliveryKind = telegram.KindDocument
		res.Hints = append(res.Hints, "unparseable audio container; falling back to lossless document")
		if thumb, _, src := findSiblingCover(path, false); len(thumb) > 0 {
			res.Thumb = thumb
			res.ThumbSource = src
		}
		return
	}
	defer func() { _ = f.Close() }()

	res.DeliveryKind = telegram.KindAudio
	res.Title = strings.TrimSpace(f.Tags.Title)
	res.Performer = strings.TrimSpace(f.Tags.Artist)
	if res.Performer == "" {
		res.Performer = strings.TrimSpace(f.Tags.AlbumArtist)
	}
	res.Album = strings.TrimSpace(f.Tags.Album)
	if f.Audio.Duration > 0 {
		res.DurationSeconds = f.Audio.Duration.Seconds()
	}
	if c := strings.TrimSpace(f.Audio.ShortCodecName()); c != "" {
		res.Codec = strings.ToLower(c)
	} else if c := strings.TrimSpace(f.Audio.Codec); c != "" {
		res.Codec = strings.ToLower(c)
	} else {
		res.Codec = strings.TrimPrefix(ext, ".")
	}

	if artworks, aerr := f.ExtractArtworkContext(ctx); aerr == nil && len(artworks) > 0 {
		for _, art := range artworks {
			if len(art.Data) == 0 {
				continue
			}
			if thumb, terr := encodeThumbBytes(art.Data); terr == nil && len(thumb) > 0 {
				res.Thumb = thumb
				res.ThumbSource = "embedded"
				break
			}
		}
	}
	if len(res.Thumb) == 0 {
		if thumb, _, src := findSiblingCover(path, false); len(thumb) > 0 {
			res.Thumb = thumb
			res.ThumbSource = src
		}
	}
}

func probeWAV(path string, res *Result) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()

	var hdr [12]byte
	if _, err := io.ReadFull(f, hdr[:]); err != nil {
		return false
	}
	if string(hdr[0:4]) != "RIFF" || string(hdr[8:12]) != "WAVE" {
		return false
	}

	var (
		byteRate uint32
		dataSize uint32
		sawFmt   bool
		sawData  bool
	)
	var chunkHdr [8]byte
	for {
		if _, err := io.ReadFull(f, chunkHdr[:]); err != nil {
			break
		}
		chunkID := string(chunkHdr[0:4])
		chunkSize := binary.LittleEndian.Uint32(chunkHdr[4:8])
		switch chunkID {
		case "fmt ":
			if chunkSize < 16 {
				return false
			}
			var fmtBuf [16]byte
			if _, err := io.ReadFull(f, fmtBuf[:]); err != nil {
				return false
			}
			byteRate = binary.LittleEndian.Uint32(fmtBuf[8:12])
			sawFmt = true
			if extra := int64(chunkSize) - 16; extra > 0 {
				if _, err := f.Seek(extra, io.SeekCurrent); err != nil {
					return false
				}
			}
		case "data":
			dataSize = chunkSize
			sawData = true
		default:
			if _, err := f.Seek(int64(chunkSize), io.SeekCurrent); err != nil {
				return false
			}
		}
		if chunkSize%2 == 1 {
			_, _ = f.Seek(1, io.SeekCurrent)
		}
		if sawFmt && sawData {
			break
		}
	}
	if !sawFmt || !sawData || byteRate == 0 {
		return false
	}
	res.Codec = "pcm"
	res.DurationSeconds = float64(dataSize) / float64(byteRate)
	return true
}
