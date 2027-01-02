package service

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/thedavidweng/tg-drive/core/manifest"
	"github.com/thedavidweng/tg-drive/core/telegram"
)

func synthJPEG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.SetRGBA(x, y, color.RGBA{R: uint8(x % 256), G: uint8(y % 256), B: 90, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 80}); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func synthPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewPaletted(image.Rect(0, 0, w, h), color.Palette{color.RGBA{R: 10, G: 120, B: 200, A: 255}})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func synthMP4(faststart bool, width, height uint16, durationSec uint32) []byte {
	box := func(typ string, payload []byte) []byte {
		out := make([]byte, 8+len(payload))
		binary.BigEndian.PutUint32(out[0:4], uint32(len(out)))
		copy(out[4:8], typ)
		copy(out[8:], payload)
		return out
	}
	ftyp := box("ftyp", []byte{'i', 's', 'o', 'm', 0, 0, 0, 0, 'i', 's', 'o', 'm'})
	mvhd := make([]byte, 100)
	binary.BigEndian.PutUint32(mvhd[12:16], 1000)
	binary.BigEndian.PutUint32(mvhd[16:20], durationSec*1000)
	binary.BigEndian.PutUint32(mvhd[20:24], 0x00010000)
	binary.BigEndian.PutUint16(mvhd[24:26], 0x0100)
	binary.BigEndian.PutUint32(mvhd[36:40], 0x00010000)
	binary.BigEndian.PutUint32(mvhd[52:56], 0x00010000)
	binary.BigEndian.PutUint32(mvhd[68:72], 0x40000000)
	binary.BigEndian.PutUint32(mvhd[96:100], 2)

	tkhd := make([]byte, 84)
	tkhd[3] = 0x03
	binary.BigEndian.PutUint32(tkhd[12:16], 1)
	binary.BigEndian.PutUint32(tkhd[20:24], durationSec*1000)
	binary.BigEndian.PutUint32(tkhd[40:44], 0x00010000)
	binary.BigEndian.PutUint32(tkhd[56:60], 0x00010000)
	binary.BigEndian.PutUint32(tkhd[72:76], 0x40000000)
	binary.BigEndian.PutUint32(tkhd[76:80], uint32(width)<<16)
	binary.BigEndian.PutUint32(tkhd[80:84], uint32(height)<<16)

	mdhd := make([]byte, 24)
	binary.BigEndian.PutUint32(mdhd[12:16], 1000)
	binary.BigEndian.PutUint32(mdhd[16:20], durationSec*1000)

	hdlr := make([]byte, 25)
	copy(hdlr[8:12], "vide")

	avc1 := make([]byte, 78)
	binary.BigEndian.PutUint16(avc1[6:8], 1)
	binary.BigEndian.PutUint16(avc1[24:26], width)
	binary.BigEndian.PutUint16(avc1[26:28], height)
	binary.BigEndian.PutUint32(avc1[28:32], 0x00480000)
	binary.BigEndian.PutUint32(avc1[32:36], 0x00480000)
	binary.BigEndian.PutUint16(avc1[40:42], 1)
	binary.BigEndian.PutUint16(avc1[74:76], 0x0018)
	binary.BigEndian.PutUint16(avc1[76:78], 0xffff)
	avc1Box := box("avc1", avc1)
	stsd := make([]byte, 8+len(avc1Box))
	binary.BigEndian.PutUint32(stsd[4:8], 1)
	copy(stsd[8:], avc1Box)

	stbl := box("stbl", bytes.Join([][]byte{box("stsd", stsd), box("stts", make([]byte, 8)), box("stsc", make([]byte, 8)), box("stsz", make([]byte, 12)), box("stco", make([]byte, 8))}, nil))
	mdia := box("mdia", bytes.Join([][]byte{box("mdhd", mdhd), box("hdlr", hdlr), box("minf", stbl)}, nil))
	trak := box("trak", bytes.Join([][]byte{box("tkhd", tkhd), mdia}, nil))
	moov := box("moov", bytes.Join([][]byte{box("mvhd", mvhd), trak}, nil))
	mdat := box("mdat", []byte("mp4-media-bytes"))
	if faststart {
		return bytes.Join([][]byte{ftyp, moov, mdat}, nil)
	}
	return bytes.Join([][]byte{ftyp, mdat, moov}, nil)
}

func synthMKV(width, height uint64, durationSec float64) []byte {
	vint := func(n uint64) []byte {
		if n < 0x7F {
			return []byte{byte(0x80 | n)}
		}
		return []byte{byte(0x40 | (n >> 8)), byte(n)}
	}
	elem := func(id, payload []byte) []byte {
		out := append([]byte(nil), id...)
		out = append(out, vint(uint64(len(payload)))...)
		return append(out, payload...)
	}
	u := func(v uint64) []byte {
		var b [8]byte
		binary.BigEndian.PutUint64(b[:], v)
		i := 0
		for i < 7 && b[i] == 0 {
			i++
		}
		return b[i:]
	}
	hdr := elem([]byte{0x1A, 0x45, 0xDF, 0xA3}, bytes.Join([][]byte{
		elem([]byte{0x42, 0x86}, []byte{1}),
		elem([]byte{0x42, 0x82}, []byte("matroska")),
		elem([]byte{0x42, 0x87}, []byte{4}),
		elem([]byte{0x42, 0x85}, []byte{2}),
	}, nil))
	var dur [8]byte
	binary.BigEndian.PutUint64(dur[:], math.Float64bits(durationSec*1000))
	info := elem([]byte{0x15, 0x49, 0xA9, 0x66}, bytes.Join([][]byte{
		elem([]byte{0x2A, 0xD7, 0xB1}, u(1_000_000)),
		elem([]byte{0x44, 0x89}, dur[:]),
	}, nil))
	vid := elem([]byte{0xE0}, bytes.Join([][]byte{elem([]byte{0xB0}, u(width)), elem([]byte{0xBA}, u(height))}, nil))
	trk := elem([]byte{0xAE}, bytes.Join([][]byte{
		elem([]byte{0xD7}, []byte{1}),
		elem([]byte{0x73, 0xC5}, []byte{1}),
		elem([]byte{0x83}, []byte{1}),
		elem([]byte{0x86}, []byte("V_MPEG4/ISO/AVC")),
		vid,
	}, nil))
	seg := elem([]byte{0x18, 0x53, 0x80, 0x67}, bytes.Join([][]byte{info, elem([]byte{0x16, 0x54, 0xAE, 0x6B}, trk)}, nil))
	return append(hdr, seg...)
}

func synthFLAC(t *testing.T, title, artist, album string, durationSec uint64, cover []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	buf.WriteString("fLaC")
	si := make([]byte, 34)
	binary.BigEndian.PutUint16(si[0:2], 4096)
	binary.BigEndian.PutUint16(si[2:4], 4096)
	val := (uint64(44100) << 44) | (uint64(1) << 41) | (uint64(15) << 36) | ((44100 * durationSec) & 0xFFFFFFFFF)
	binary.BigEndian.PutUint64(si[10:18], val)
	buf.Write([]byte{0x00, 0x00, 0x00, 34})
	buf.Write(si)

	var vc bytes.Buffer
	wstr := func(s string) {
		var l [4]byte
		binary.LittleEndian.PutUint32(l[:], uint32(len(s)))
		vc.Write(l[:])
		vc.WriteString(s)
	}
	wstr("test")
	comments := []string{"TITLE=" + title, "ARTIST=" + artist, "ALBUM=" + album}
	var cnt [4]byte
	binary.LittleEndian.PutUint32(cnt[:], uint32(len(comments)))
	vc.Write(cnt[:])
	for _, c := range comments {
		wstr(c)
	}
	vcHdr := byte(0x04)
	if len(cover) == 0 {
		vcHdr |= 0x80
	}
	buf.Write([]byte{vcHdr, byte(vc.Len() >> 16), byte(vc.Len() >> 8), byte(vc.Len())})
	buf.Write(vc.Bytes())
	if len(cover) > 0 {
		var pic bytes.Buffer
		w32 := func(v uint32) {
			var b [4]byte
			binary.BigEndian.PutUint32(b[:], v)
			pic.Write(b[:])
		}
		w32(3)
		w32(uint32(len("image/jpeg")))
		pic.WriteString("image/jpeg")
		w32(0)
		w32(0)
		w32(0)
		w32(0)
		w32(0)
		w32(uint32(len(cover)))
		pic.Write(cover)
		buf.Write([]byte{0x86, byte(pic.Len() >> 16), byte(pic.Len() >> 8), byte(pic.Len())})
		buf.Write(pic.Bytes())
	}
	return buf.Bytes()
}

func synthEPUB(t *testing.T, title, author string, cover []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	add := func(name string, data []byte) {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	add("META-INF/container.xml", []byte(`<?xml version="1.0"?><container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container"><rootfiles><rootfile full-path="content.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`))
	add("content.opf", []byte(`<package xmlns="http://www.idpf.org/2007/opf" version="2.0"><metadata xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:title>`+title+`</dc:title><dc:creator>`+author+`</dc:creator><meta name="cover" content="c"/></metadata><manifest><item id="c" href="cover.jpg" media-type="image/jpeg"/></manifest></package>`))
	add("cover.jpg", cover)
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestAutoPresentationSingleUploadsAndPhotoDegradation(t *testing.T) {
	app, tg := testApp(t)
	loginAndInit(t, app, tg)
	ctx := context.Background()
	tgChID, _ := app.tgChannelID(ctx)

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "poster.jpg"), synthJPEG(t, 640, 960), 0o644); err != nil {
		t.Fatal(err)
	}

	// Faststart MP4 -> KindVideo, supports_streaming=true, Thumb + VideoCover + collapsed blockquote caption.
	fastBytes := synthMP4(true, 1920, 1080, 5400)
	fastPath := filepath.Join(dir, "Film (2024).mp4")
	if err := os.WriteFile(fastPath, fastBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	upFast, err := app.UploadFile(ctx, fastPath, "/movies/Film (2024).mp4", ConflictFail, false, UploadOptions{Profile: "video"})
	if err != nil {
		t.Fatal(err)
	}
	msgFast := messageByID(t, tg, tgChID, upFast.MessageID)
	if msgFast.Kind != telegram.KindVideo || msgFast.Video == nil || !msgFast.Video.SupportsStreaming || msgFast.Video.Width != 1920 || msgFast.Video.Height != 1080 {
		t.Fatalf("faststart video msg = kind %q video %+v", msgFast.Kind, msgFast.Video)
	}
	if len(msgFast.Thumb) == 0 || len(msgFast.VideoCover) == 0 {
		t.Fatalf("expected Thumb and VideoCover on single video post: thumb=%d cover=%d", len(msgFast.Thumb), len(msgFast.VideoCover))
	}
	if len(msgFast.CaptionEntities) != 1 || msgFast.CaptionEntities[0].Type != telegram.EntityBlockquote || !msgFast.CaptionEntities[0].Collapsed {
		t.Fatalf("caption entities = %+v, want collapsed blockquote", msgFast.CaptionEntities)
	}
	if strings.Contains(msgFast.Caption, "/movies/") || strings.Contains(msgFast.Caption, "#td_") {
		t.Fatalf("caption leaked internal path or tag: %q", msgFast.Caption)
	}
	if manifest.UTF16Units(msgFast.Caption) > manifest.DefaultCaptionBudget-manifest.DefaultMargin {
		t.Fatalf("caption exceeded UTF-16 budget: %d", manifest.UTF16Units(msgFast.Caption))
	}
	if !bytes.Equal(msgFast.Data, fastBytes) {
		t.Fatal("uploaded video bytes differ from source")
	}

	// Non-faststart MP4 and MKV keep supports_streaming=false and exact original bytes.
	slowBytes := synthMP4(false, 1280, 720, 120)
	slowPath := filepath.Join(dir, "slow.mp4")
	if err := os.WriteFile(slowPath, slowBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	upSlow, err := app.UploadFile(ctx, slowPath, "/movies/slow.mp4", ConflictFail, false, UploadOptions{})
	if err != nil {
		t.Fatal(err)
	}
	msgSlow := messageByID(t, tg, tgChID, upSlow.MessageID)
	if msgSlow.Kind != telegram.KindVideo || msgSlow.Video == nil || msgSlow.Video.SupportsStreaming || !bytes.Equal(msgSlow.Data, slowBytes) {
		t.Fatalf("non-faststart video = kind %q video %+v", msgSlow.Kind, msgSlow.Video)
	}

	mkvBytes := synthMKV(1920, 1080, 600)
	mkvPath := filepath.Join(dir, "show.mkv")
	if err := os.WriteFile(mkvPath, mkvBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	upMKV, err := app.UploadFile(ctx, mkvPath, "/movies/show.mkv", ConflictFail, false, UploadOptions{})
	if err != nil {
		t.Fatal(err)
	}
	msgMKV := messageByID(t, tg, tgChID, upMKV.MessageID)
	if msgMKV.Kind != telegram.KindVideo || msgMKV.Video == nil || msgMKV.Video.SupportsStreaming || msgMKV.Video.Width != 1920 {
		t.Fatalf("mkv video = kind %q video %+v", msgMKV.Kind, msgMKV.Video)
	}

	// EPUB -> lossless document + extracted cover thumb.
	epubPath := filepath.Join(dir, "dune.epub")
	if err := os.WriteFile(epubPath, synthEPUB(t, "Dune", "Frank Herbert", synthJPEG(t, 400, 600)), 0o644); err != nil {
		t.Fatal(err)
	}
	upEPUB, err := app.UploadFile(ctx, epubPath, "/books/dune.epub", ConflictFail, false, UploadOptions{})
	if err != nil {
		t.Fatal(err)
	}
	msgEPUB := messageByID(t, tg, tgChID, upEPUB.MessageID)
	if msgEPUB.Kind != telegram.KindDocument || len(msgEPUB.Thumb) == 0 {
		t.Fatalf("epub msg = kind %q thumb=%d", msgEPUB.Kind, len(msgEPUB.Thumb))
	}

	// Photo default = lossless document + thumb; --as photo degrades on extreme aspect ratio and RAW.
	panoPath := filepath.Join(dir, "pano.png")
	if err := os.WriteFile(panoPath, synthPNG(t, 2100, 100), 0o644); err != nil {
		t.Fatal(err)
	}
	upPano, err := app.UploadFileAs(ctx, panoPath, "/photos/pano.png", ConflictFail, false, Presentation{Kind: telegram.KindPhoto}, UploadOptions{})
	if err != nil {
		t.Fatal(err)
	}
	msgPano := messageByID(t, tg, tgChID, upPano.MessageID)
	if msgPano.Kind != telegram.KindDocument || len(msgPano.Thumb) == 0 {
		t.Fatalf("extreme-aspect photo must degrade to lossless document + thumb: kind=%q thumb=%d", msgPano.Kind, len(msgPano.Thumb))
	}

	rawPath := filepath.Join(dir, "shot.arw")
	if err := os.WriteFile(rawPath, []byte("sony-arw-raw-bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	upRaw, err := app.UploadFileAs(ctx, rawPath, "/photos/shot.arw", ConflictFail, false, Presentation{Kind: telegram.KindPhoto}, UploadOptions{})
	if err != nil {
		t.Fatal(err)
	}
	msgRaw := messageByID(t, tg, tgChID, upRaw.MessageID)
	if msgRaw.Kind != telegram.KindDocument {
		t.Fatalf("RAW photo must degrade to document, got %q", msgRaw.Kind)
	}
}

func TestRecursiveAudioGroupingAndScanRebuild(t *testing.T) {
	app, tg := testApp(t)
	loginAndInit(t, app, tg)
	ctx := context.Background()
	tgChID, _ := app.tgChannelID(ctx)

	albumDir := filepath.Join(t.TempDir(), "album")
	if err := os.MkdirAll(albumDir, 0o755); err != nil {
		t.Fatal(err)
	}
	cover := synthJPEG(t, 500, 500)
	if err := os.WriteFile(filepath.Join(albumDir, "cover.jpg"), cover, 0o644); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 12; i++ {
		name := fmt.Sprintf("%02d-track.flac", i)
		var embedded []byte
		if i%2 == 0 {
			embedded = cover
		}
		data := synthFLAC(t, fmt.Sprintf("Track %02d", i), "Synth Band", "Album One", uint64(180+i), embedded)
		if err := os.WriteFile(filepath.Join(albumDir, name), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	res, err := app.UploadRecursive(ctx, albumDir, "/music/album", ConflictFail, false, false, false, UploadOptions{Profile: "music"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Uploaded != 13 || res.Failed != 0 {
		t.Fatalf("recursive audio upload = %+v, want 13 uploaded", res)
	}
	// 12 audio tracks must split into 2 audio-only media groups (10 + 2), separate from cover.jpg.
	if len(res.Albums) != 2 || len(res.Albums[0].MessageIDs) != 10 || len(res.Albums[1].MessageIDs) != 2 {
		t.Fatalf("audio groups = %+v, want 2 groups of 10 and 2", res.Albums)
	}
	for _, g := range res.Albums {
		for _, id := range g.MessageIDs {
			m := messageByID(t, tg, tgChID, id)
			if m.Kind != telegram.KindAudio || m.Audio == nil || m.Audio.Performer != "Synth Band" || len(m.Thumb) == 0 {
				t.Fatalf("audio member %d = kind %q audio %+v thumb=%d", id, m.Kind, m.Audio, len(m.Thumb))
			}
		}
	}

	// Wipe index and verify full scan reconstructs all 13 files (including audio media groups!).
	wipeIndex(t, app)
	scanRes, err := app.Scan(ctx, ScanOptions{Full: true})
	if err != nil {
		t.Fatal(err)
	}
	if scanRes.Active != 13 {
		t.Fatalf("rebuilt active = %d, want 13", scanRes.Active)
	}
}
