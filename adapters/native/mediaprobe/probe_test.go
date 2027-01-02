package mediaprobe_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/hex"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/thedavidweng/tg-drive/adapters/native/mediaprobe"
	"github.com/thedavidweng/tg-drive/core/telegram"
	"lukechampine.com/blake3"
)

func fileHash(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	h := blake3.Sum256(b)
	return hex.EncodeToString(h[:])
}

func makeJPEG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.SetRGBA(x, y, color.RGBA{R: uint8(x % 256), G: uint8(y % 256), B: 128, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 85}); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func makePNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewPaletted(image.Rect(0, 0, w, h), color.Palette{color.RGBA{R: 20, G: 100, B: 200, A: 255}})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func assertValidThumb(t *testing.T, thumb []byte) {
	t.Helper()
	if len(thumb) == 0 {
		t.Fatal("expected non-empty JPEG thumb")
	}
	if len(thumb) > mediaprobe.MaxThumbBytes {
		t.Fatalf("thumb size %d exceeds %d", len(thumb), mediaprobe.MaxThumbBytes)
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(thumb))
	if err != nil {
		t.Fatalf("decode thumb: %v", err)
	}
	if format != "jpeg" {
		t.Fatalf("thumb format = %q, want jpeg", format)
	}
	if cfg.Width > mediaprobe.MaxThumbDimension || cfg.Height > mediaprobe.MaxThumbDimension {
		t.Fatalf("thumb dims %dx%d exceed %dpx", cfg.Width, cfg.Height, mediaprobe.MaxThumbDimension)
	}
}

func mp4Box(boxType string, payload []byte) []byte {
	out := make([]byte, 8+len(payload))
	binary.BigEndian.PutUint32(out[0:4], uint32(len(out)))
	copy(out[4:8], boxType)
	copy(out[8:], payload)
	return out
}

func buildSyntheticMP4(faststart bool, width, height uint16, durationSec uint32) []byte {
	// ftyp box: major brand "isom", minor 0, compatible "isom"
	ftypPayload := []byte{'i', 's', 'o', 'm', 0, 0, 0, 0, 'i', 's', 'o', 'm'}
	ftyp := mp4Box("ftyp", ftypPayload)

	// mvhd v0 (100 bytes payload)
	mvhdPayload := make([]byte, 100)
	binary.BigEndian.PutUint32(mvhdPayload[12:16], 1000)             // timescale
	binary.BigEndian.PutUint32(mvhdPayload[16:20], durationSec*1000) // duration
	binary.BigEndian.PutUint32(mvhdPayload[20:24], 0x00010000)       // rate
	binary.BigEndian.PutUint16(mvhdPayload[24:26], 0x0100)           // volume
	// unity matrix at offset 36
	binary.BigEndian.PutUint32(mvhdPayload[36:40], 0x00010000)
	binary.BigEndian.PutUint32(mvhdPayload[52:56], 0x00010000)
	binary.BigEndian.PutUint32(mvhdPayload[68:72], 0x40000000)
	binary.BigEndian.PutUint32(mvhdPayload[96:100], 2) // next_track_id
	mvhd := mp4Box("mvhd", mvhdPayload)

	// tkhd v0 (84 bytes payload)
	tkhdPayload := make([]byte, 84)
	tkhdPayload[3] = 0x03                                            // flags: enabled + in movie
	binary.BigEndian.PutUint32(tkhdPayload[12:16], 1)                // track_id
	binary.BigEndian.PutUint32(tkhdPayload[20:24], durationSec*1000) // duration
	binary.BigEndian.PutUint32(tkhdPayload[40:44], 0x00010000)
	binary.BigEndian.PutUint32(tkhdPayload[56:60], 0x00010000)
	binary.BigEndian.PutUint32(tkhdPayload[72:76], 0x40000000)
	binary.BigEndian.PutUint32(tkhdPayload[76:80], uint32(width)<<16)
	binary.BigEndian.PutUint32(tkhdPayload[80:84], uint32(height)<<16)
	tkhd := mp4Box("tkhd", tkhdPayload)

	// mdhd v0 (24 bytes payload)
	mdhdPayload := make([]byte, 24)
	binary.BigEndian.PutUint32(mdhdPayload[12:16], 1000)
	binary.BigEndian.PutUint32(mdhdPayload[16:20], durationSec*1000)
	mdhd := mp4Box("mdhd", mdhdPayload)

	// hdlr (25 bytes payload, handler_type="vide")
	hdlrPayload := make([]byte, 25)
	copy(hdlrPayload[8:12], "vide")
	hdlr := mp4Box("hdlr", hdlrPayload)

	// avc1 visual sample entry (78 bytes payload)
	avc1Payload := make([]byte, 78)
	binary.BigEndian.PutUint16(avc1Payload[6:8], 1) // data_reference_index
	binary.BigEndian.PutUint16(avc1Payload[24:26], width)
	binary.BigEndian.PutUint16(avc1Payload[26:28], height)
	binary.BigEndian.PutUint32(avc1Payload[28:32], 0x00480000)
	binary.BigEndian.PutUint32(avc1Payload[32:36], 0x00480000)
	binary.BigEndian.PutUint16(avc1Payload[40:42], 1)
	binary.BigEndian.PutUint16(avc1Payload[74:76], 0x0018)
	binary.BigEndian.PutUint16(avc1Payload[76:78], 0xffff)
	avc1 := mp4Box("avc1", avc1Payload)

	stsdPayload := make([]byte, 8+len(avc1))
	binary.BigEndian.PutUint32(stsdPayload[4:8], 1) // entry_count
	copy(stsdPayload[8:], avc1)
	stsd := mp4Box("stsd", stsdPayload)
	stts := mp4Box("stts", make([]byte, 8))
	stsc := mp4Box("stsc", make([]byte, 8))
	stsz := mp4Box("stsz", make([]byte, 12))
	stco := mp4Box("stco", make([]byte, 8))

	stbl := mp4Box("stbl", bytes.Join([][]byte{stsd, stts, stsc, stsz, stco}, nil))
	minf := mp4Box("minf", stbl)
	mdia := mp4Box("mdia", bytes.Join([][]byte{mdhd, hdlr, minf}, nil))
	trak := mp4Box("trak", bytes.Join([][]byte{tkhd, mdia}, nil))
	moov := mp4Box("moov", bytes.Join([][]byte{mvhd, trak}, nil))
	mdat := mp4Box("mdat", []byte("synthetic-media-payload"))

	if faststart {
		return bytes.Join([][]byte{ftyp, moov, mdat}, nil)
	}
	return bytes.Join([][]byte{ftyp, mdat, moov}, nil)
}

func ebmlVINT(n uint64) []byte {
	switch {
	case n < 0x7F:
		return []byte{byte(0x80 | n)}
	case n < 0x3FFF:
		return []byte{byte(0x40 | (n >> 8)), byte(n)}
	default:
		return []byte{byte(0x20 | (n >> 16)), byte(n >> 8), byte(n)}
	}
}

func ebmlElem(id, payload []byte) []byte {
	out := make([]byte, 0, len(id)+3+len(payload))
	out = append(out, id...)
	out = append(out, ebmlVINT(uint64(len(payload)))...)
	out = append(out, payload...)
	return out
}

func ebmlUint(val uint64) []byte {
	var buf [8]byte
	binary.BigEndian.PutUint64(buf[:], val)
	i := 0
	for i < 7 && buf[i] == 0 {
		i++
	}
	return buf[i:]
}

func buildSyntheticMKV(docType, codecID string, width, height uint64, durationSec float64) []byte {
	// EBML header (0x1A45DFA3)
	ebmlBody := bytes.Join([][]byte{
		ebmlElem([]byte{0x42, 0x86}, []byte{1}), // EBMLVersion
		ebmlElem([]byte{0x42, 0x82}, []byte(docType)),
		ebmlElem([]byte{0x42, 0x87}, []byte{4}), // DocTypeVersion
		ebmlElem([]byte{0x42, 0x85}, []byte{2}), // DocTypeReadVersion
	}, nil)
	header := ebmlElem([]byte{0x1A, 0x45, 0xDF, 0xA3}, ebmlBody)

	// Segment Info (0x1549A966): TimecodeScale = 1_000_000 (1ms), Duration in ms (float64)
	var durBytes [8]byte
	binary.BigEndian.PutUint64(durBytes[:], math.Float64bits(durationSec*1000))
	info := ebmlElem([]byte{0x15, 0x49, 0xA9, 0x66}, bytes.Join([][]byte{
		ebmlElem([]byte{0x2A, 0xD7, 0xB1}, ebmlUint(1_000_000)),
		ebmlElem([]byte{0x44, 0x89}, durBytes[:]),
	}, nil))

	// Tracks (0x1654AE6B) -> TrackEntry (0xAE)
	video := ebmlElem([]byte{0xE0}, bytes.Join([][]byte{
		ebmlElem([]byte{0xB0}, ebmlUint(width)),
		ebmlElem([]byte{0xBA}, ebmlUint(height)),
	}, nil))
	trackEntry := ebmlElem([]byte{0xAE}, bytes.Join([][]byte{
		ebmlElem([]byte{0xD7}, []byte{1}),       // TrackNumber
		ebmlElem([]byte{0x73, 0xC5}, []byte{1}), // TrackUID
		ebmlElem([]byte{0x83}, []byte{1}),       // TrackType = video
		ebmlElem([]byte{0x86}, []byte(codecID)),
		video,
	}, nil))
	tracks := ebmlElem([]byte{0x16, 0x54, 0xAE, 0x6B}, trackEntry)

	segment := ebmlElem([]byte{0x18, 0x53, 0x80, 0x67}, bytes.Join([][]byte{info, tracks}, nil))
	return append(header, segment...)
}

func buildSyntheticFLAC(t *testing.T, title, artist, album string, durationSec uint64, coverJPEG []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	buf.WriteString("fLaC")

	// Block 0: STREAMINFO (type 0, length 34)
	const sampleRate = 44100
	totalSamples := sampleRate * durationSec
	si := make([]byte, 34)
	binary.BigEndian.PutUint16(si[0:2], 4096)
	binary.BigEndian.PutUint16(si[2:4], 4096)
	// bytes 10..17: 20-bit sampleRate | 3-bit (channels-1) | 5-bit (bps-1) | 36-bit totalSamples
	val := (uint64(sampleRate) << 44) | (uint64(1) << 41) | (uint64(15) << 36) | (totalSamples & 0xFFFFFFFFF)
	binary.BigEndian.PutUint64(si[10:18], val)
	buf.Write([]byte{0x00, 0x00, 0x00, 34})
	buf.Write(si)

	// Block 1: VORBIS_COMMENT (type 4)
	var vc bytes.Buffer
	writeVCStr := func(s string) {
		var l [4]byte
		binary.LittleEndian.PutUint32(l[:], uint32(len(s)))
		vc.Write(l[:])
		vc.WriteString(s)
	}
	writeVCStr("tg-drive-test")
	comments := []string{"TITLE=" + title, "ARTIST=" + artist, "ALBUM=" + album}
	var cnt [4]byte
	binary.LittleEndian.PutUint32(cnt[:], uint32(len(comments)))
	vc.Write(cnt[:])
	for _, c := range comments {
		writeVCStr(c)
	}
	vcType := byte(0x04)
	if len(coverJPEG) == 0 {
		vcType |= 0x80 // last metadata block
	}
	buf.Write([]byte{vcType, byte(vc.Len() >> 16), byte(vc.Len() >> 8), byte(vc.Len())})
	buf.Write(vc.Bytes())

	// Block 2: PICTURE (type 6, last=0x86)
	if len(coverJPEG) > 0 {
		var pic bytes.Buffer
		writeBE32 := func(v uint32) {
			var b [4]byte
			binary.BigEndian.PutUint32(b[:], v)
			pic.Write(b[:])
		}
		writeBE32(3) // Front Cover
		mime := "image/jpeg"
		writeBE32(uint32(len(mime)))
		pic.WriteString(mime)
		writeBE32(0) // description
		writeBE32(0)
		writeBE32(0)
		writeBE32(0)
		writeBE32(0)
		writeBE32(uint32(len(coverJPEG)))
		pic.Write(coverJPEG)
		buf.Write([]byte{0x86, byte(pic.Len() >> 16), byte(pic.Len() >> 8), byte(pic.Len())})
		buf.Write(pic.Bytes())
	}

	return buf.Bytes()
}

func buildSyntheticWAV(durationSec int) []byte {
	const sampleRate = 44100
	const channels = 2
	const bitsPerSample = 16
	byteRate := sampleRate * channels * (bitsPerSample / 8)
	dataSize := byteRate * durationSec
	// Note: keep test file small by writing minimal data header with declared size? No, write real 1s or small sampleRate!
	// Use 8000 Hz mono 8-bit so 10 seconds is only 80 KB!
	_ = byteRate
	_ = dataSize
	sr := uint32(8000)
	ch := uint16(1)
	bps := uint16(8)
	br := sr * uint32(ch) * uint32(bps/8)
	ds := br * uint32(durationSec)

	out := make([]byte, 44+ds)
	copy(out[0:4], "RIFF")
	binary.LittleEndian.PutUint32(out[4:8], 36+ds)
	copy(out[8:12], "WAVE")
	copy(out[12:16], "fmt ")
	binary.LittleEndian.PutUint32(out[16:20], 16)
	binary.LittleEndian.PutUint16(out[20:22], 1) // PCM
	binary.LittleEndian.PutUint16(out[22:24], ch)
	binary.LittleEndian.PutUint32(out[24:28], sr)
	binary.LittleEndian.PutUint32(out[28:32], br)
	binary.LittleEndian.PutUint16(out[32:34], ch*(bps/8))
	binary.LittleEndian.PutUint16(out[34:36], bps)
	copy(out[36:40], "data")
	binary.LittleEndian.PutUint32(out[40:44], ds)
	return out
}

func buildSyntheticEPUB(t *testing.T, title, author string, coverJPEG []byte) []byte {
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
	add("META-INF/container.xml", []byte(`<?xml version="1.0"?>
<container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container">
  <rootfiles>
    <rootfile full-path="OEBPS/content.opf" media-type="application/oebps-package+xml"/>
  </rootfiles>
</container>`))
	add("OEBPS/content.opf", []byte(`<?xml version="1.0" encoding="utf-8"?>
<package xmlns="http://www.idpf.org/2007/opf" version="2.0">
  <metadata xmlns:dc="http://purl.org/dc/elements/1.1/">
    <dc:title>`+title+`</dc:title>
    <dc:creator>`+author+`</dc:creator>
    <meta name="cover" content="cover-img"/>
  </metadata>
  <manifest>
    <item id="cover-img" href="images/cover.jpg" media-type="image/jpeg"/>
  </manifest>
</package>`))
	add("OEBPS/images/cover.jpg", coverJPEG)
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func buildSyntheticCBZ(t *testing.T, firstPNG, secondJPEG []byte) []byte {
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
	add("__MACOSX/._001.png", []byte("appledouble"))
	add("002.jpg", secondJPEG)
	add("001.png", firstPNG)
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestProbeVideoMP4FastStartAndNonFastStart(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()

	poster := makeJPEG(t, 800, 1200)
	if err := os.WriteFile(filepath.Join(dir, "poster.jpg"), poster, 0o644); err != nil {
		t.Fatal(err)
	}

	fastPath := filepath.Join(dir, "fast.mp4")
	if err := os.WriteFile(fastPath, buildSyntheticMP4(true, 1920, 1080, 120), 0o644); err != nil {
		t.Fatal(err)
	}
	beforeFast := fileHash(t, fastPath)

	res, err := mediaprobe.Probe(ctx, fastPath, mediaprobe.Options{Profile: mediaprobe.ProfileVideo})
	if err != nil {
		t.Fatal(err)
	}
	if fileHash(t, fastPath) != beforeFast {
		t.Fatal("probing modified faststart mp4 bytes")
	}
	if res.Class != mediaprobe.ClassVideo || res.DeliveryKind != telegram.KindVideo {
		t.Fatalf("class=%q delivery=%q", res.Class, res.DeliveryKind)
	}
	if res.Width != 1920 || res.Height != 1080 || res.DurationSeconds != 120 {
		t.Fatalf("video dims/dur = %dx%d %.1fs", res.Width, res.Height, res.DurationSeconds)
	}
	if res.FastStart == nil || !*res.FastStart || !res.SupportsStreaming {
		t.Fatalf("faststart=%v streaming=%v, want true/true", res.FastStart, res.SupportsStreaming)
	}
	assertValidThumb(t, res.Thumb)
	if len(res.VideoCover) == 0 {
		t.Fatal("expected VideoCover from sibling poster.jpg")
	}

	slowPath := filepath.Join(dir, "slow.mp4")
	if err := os.WriteFile(slowPath, buildSyntheticMP4(false, 1280, 720, 90), 0o644); err != nil {
		t.Fatal(err)
	}
	beforeSlow := fileHash(t, slowPath)

	slowRes, err := mediaprobe.Probe(ctx, slowPath, mediaprobe.Options{Profile: mediaprobe.ProfileVideo})
	if err != nil {
		t.Fatal(err)
	}
	if fileHash(t, slowPath) != beforeSlow {
		t.Fatal("probing modified non-faststart mp4 bytes")
	}
	if slowRes.DeliveryKind != telegram.KindVideo || slowRes.SupportsStreaming {
		t.Fatalf("non-faststart delivery=%q streaming=%v, want video/false", slowRes.DeliveryKind, slowRes.SupportsStreaming)
	}
	if slowRes.FastStart == nil || *slowRes.FastStart {
		t.Fatalf("faststart = %v, want false", slowRes.FastStart)
	}
	if !strings.Contains(strings.Join(slowRes.Hints, "\n"), "faststart: false") {
		t.Fatalf("hints = %v, want faststart: false advisory", slowRes.Hints)
	}
	assertValidThumb(t, slowRes.Thumb)
}

func TestProbeVideoMKVAndWebM(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()

	mkvPath := filepath.Join(dir, "movie.mkv")
	if err := os.WriteFile(mkvPath, buildSyntheticMKV("matroska", "V_MPEG4/ISO/AVC", 1920, 1080, 5400), 0o644); err != nil {
		t.Fatal(err)
	}
	beforeMKV := fileHash(t, mkvPath)
	res, err := mediaprobe.Probe(ctx, mkvPath, mediaprobe.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if fileHash(t, mkvPath) != beforeMKV {
		t.Fatal("probing modified mkv bytes")
	}
	if res.DeliveryKind != telegram.KindVideo || res.SupportsStreaming {
		t.Fatalf("mkv delivery=%q streaming=%v", res.DeliveryKind, res.SupportsStreaming)
	}
	if res.Width != 1920 || res.Height != 1080 || res.DurationSeconds < 5399 || res.DurationSeconds > 5401 {
		t.Fatalf("mkv dims/dur = %dx%d %.2fs", res.Width, res.Height, res.DurationSeconds)
	}
	if res.Codec == "" {
		t.Fatal("expected mkv codec hint")
	}

	webmPath := filepath.Join(dir, "clip.webm")
	if err := os.WriteFile(webmPath, buildSyntheticMKV("webm", "V_VP9", 1280, 720, 42), 0o644); err != nil {
		t.Fatal(err)
	}
	wres, err := mediaprobe.Probe(ctx, webmPath, mediaprobe.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if wres.DeliveryKind != telegram.KindVideo || wres.Width != 1280 || wres.Height != 720 || wres.SupportsStreaming {
		t.Fatalf("webm probe = %+v", wres)
	}
}

func TestProbeAudioFLACWithArtworkAndWAV(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()

	flacPath := filepath.Join(dir, "01.flac")
	if err := os.WriteFile(flacPath, buildSyntheticFLAC(t, "Ocean", "Wave", "Tides", 180, makeJPEG(t, 600, 600)), 0o644); err != nil {
		t.Fatal(err)
	}
	before := fileHash(t, flacPath)
	res, err := mediaprobe.Probe(ctx, flacPath, mediaprobe.Options{Profile: mediaprobe.ProfileMusic})
	if err != nil {
		t.Fatal(err)
	}
	if fileHash(t, flacPath) != before {
		t.Fatal("probing modified flac bytes")
	}
	if res.Class != mediaprobe.ClassAudio || res.DeliveryKind != telegram.KindAudio {
		t.Fatalf("audio class=%q delivery=%q", res.Class, res.DeliveryKind)
	}
	if res.Title != "Ocean" || res.Performer != "Wave" || res.Album != "Tides" || int(res.DurationSeconds) != 180 {
		t.Fatalf("audio tags = title=%q performer=%q album=%q dur=%.1f", res.Title, res.Performer, res.Album, res.DurationSeconds)
	}
	assertValidThumb(t, res.Thumb)

	wavPath := filepath.Join(dir, "sample.wav")
	if err := os.WriteFile(wavPath, buildSyntheticWAV(10), 0o644); err != nil {
		t.Fatal(err)
	}
	wavRes, err := mediaprobe.Probe(ctx, wavPath, mediaprobe.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if wavRes.DeliveryKind != telegram.KindAudio || int(wavRes.DurationSeconds) != 10 {
		t.Fatalf("wav probe = delivery=%q dur=%.1f", wavRes.DeliveryKind, wavRes.DurationSeconds)
	}
}

func TestProbeBooksEPUBCBZAndPDF(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()

	epubPath := filepath.Join(dir, "dune.epub")
	if err := os.WriteFile(epubPath, buildSyntheticEPUB(t, "Dune", "Frank Herbert", makeJPEG(t, 600, 900)), 0o644); err != nil {
		t.Fatal(err)
	}
	before := fileHash(t, epubPath)
	epubRes, err := mediaprobe.Probe(ctx, epubPath, mediaprobe.Options{Profile: mediaprobe.ProfileBooks})
	if err != nil {
		t.Fatal(err)
	}
	if fileHash(t, epubPath) != before {
		t.Fatal("probing modified epub bytes")
	}
	if epubRes.Class != mediaprobe.ClassBook || epubRes.DeliveryKind != telegram.KindDocument {
		t.Fatalf("epub class=%q delivery=%q", epubRes.Class, epubRes.DeliveryKind)
	}
	if epubRes.Title != "Dune" || epubRes.Performer != "Frank Herbert" {
		t.Fatalf("epub meta title=%q author=%q", epubRes.Title, epubRes.Performer)
	}
	assertValidThumb(t, epubRes.Thumb)

	cbzPath := filepath.Join(dir, "vol1.cbz")
	if err := os.WriteFile(cbzPath, buildSyntheticCBZ(t, makePNG(t, 500, 700), makeJPEG(t, 400, 600)), 0o644); err != nil {
		t.Fatal(err)
	}
	cbzRes, err := mediaprobe.Probe(ctx, cbzPath, mediaprobe.Options{Profile: mediaprobe.ProfileBooks})
	if err != nil {
		t.Fatal(err)
	}
	if cbzRes.DeliveryKind != telegram.KindDocument {
		t.Fatalf("cbz delivery=%q", cbzRes.DeliveryKind)
	}
	assertValidThumb(t, cbzRes.Thumb)

	pdfDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(pdfDir, "cover.jpg"), makeJPEG(t, 500, 700), 0o644); err != nil {
		t.Fatal(err)
	}
	pdfPath := filepath.Join(pdfDir, "manual.pdf")
	if err := os.WriteFile(pdfPath, []byte("%PDF-1.4\n%%EOF\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	pdfRes, err := mediaprobe.Probe(ctx, pdfPath, mediaprobe.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if pdfRes.DeliveryKind != telegram.KindDocument {
		t.Fatalf("pdf delivery=%q", pdfRes.DeliveryKind)
	}
	assertValidThumb(t, pdfRes.Thumb)
}

func TestProbePhotosLosslessDefaultAndLimitDegradation(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()

	normalPath := filepath.Join(dir, "normal.jpg")
	if err := os.WriteFile(normalPath, makeJPEG(t, 800, 600), 0o644); err != nil {
		t.Fatal(err)
	}
	// Default: lossless document + auto-generated <=320px JPEG thumb.
	losslessRes, err := mediaprobe.Probe(ctx, normalPath, mediaprobe.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if losslessRes.Class != mediaprobe.ClassPhoto || losslessRes.DeliveryKind != telegram.KindDocument {
		t.Fatalf("default photo class=%q delivery=%q, want photo/document", losslessRes.Class, losslessRes.DeliveryKind)
	}
	assertValidThumb(t, losslessRes.Thumb)

	// Opt-in native photo within limits stays photo.
	nativeRes, err := mediaprobe.Probe(ctx, normalPath, mediaprobe.Options{WantNativePhoto: true})
	if err != nil {
		t.Fatal(err)
	}
	if nativeRes.DeliveryKind != telegram.KindPhoto {
		t.Fatalf("valid native photo delivery=%q, want photo", nativeRes.DeliveryKind)
	}

	// Exceeds w+h > 10000 -> degrades to lossless document + thumb.
	hugeDimsPath := filepath.Join(dir, "huge.png")
	if err := os.WriteFile(hugeDimsPath, makePNG(t, 6000, 5000), 0o644); err != nil {
		t.Fatal(err)
	}
	hugeRes, err := mediaprobe.Probe(ctx, hugeDimsPath, mediaprobe.Options{WantNativePhoto: true})
	if err != nil {
		t.Fatal(err)
	}
	if hugeRes.DeliveryKind != telegram.KindDocument || len(hugeRes.Hints) == 0 {
		t.Fatalf("huge dims delivery=%q hints=%v, want document + hint", hugeRes.DeliveryKind, hugeRes.Hints)
	}
	assertValidThumb(t, hugeRes.Thumb)

	// Extreme aspect ratio > 20:1 -> degrades to lossless document + thumb.
	panoPath := filepath.Join(dir, "pano.png")
	if err := os.WriteFile(panoPath, makePNG(t, 2100, 100), 0o644); err != nil {
		t.Fatal(err)
	}
	panoRes, err := mediaprobe.Probe(ctx, panoPath, mediaprobe.Options{WantNativePhoto: true})
	if err != nil {
		t.Fatal(err)
	}
	if panoRes.DeliveryKind != telegram.KindDocument || len(panoRes.Hints) == 0 {
		t.Fatalf("panorama delivery=%q hints=%v, want document + hint", panoRes.DeliveryKind, panoRes.Hints)
	}
	assertValidThumb(t, panoRes.Thumb)

	// Oversized > 10 MiB JPEG -> degrades to lossless document + thumb.
	bigPhotoPath := filepath.Join(dir, "oversize.jpg")
	bigJPEG := append(makeJPEG(t, 400, 300), bytes.Repeat([]byte{0x00}, mediaprobe.MaxTelegramPhotoBytes+1024)...)
	if err := os.WriteFile(bigPhotoPath, bigJPEG, 0o644); err != nil {
		t.Fatal(err)
	}
	bigRes, err := mediaprobe.Probe(ctx, bigPhotoPath, mediaprobe.Options{WantNativePhoto: true})
	if err != nil {
		t.Fatal(err)
	}
	if bigRes.DeliveryKind != telegram.KindDocument || len(bigRes.Hints) == 0 {
		t.Fatalf("oversize photo delivery=%q hints=%v, want document + hint", bigRes.DeliveryKind, bigRes.Hints)
	}
	assertValidThumb(t, bigRes.Thumb)

	// RAW format -> always lossless document even when native photo requested.
	for _, ext := range []string{".arw", ".dng", ".raf", ".cr3", ".heic"} {
		rawPath := filepath.Join(dir, "shot"+ext)
		if err := os.WriteFile(rawPath, []byte("raw-camera-sensor-bytes"), 0o644); err != nil {
			t.Fatal(err)
		}
		rawRes, err := mediaprobe.Probe(ctx, rawPath, mediaprobe.Options{WantNativePhoto: true})
		if err != nil {
			t.Fatal(err)
		}
		if rawRes.DeliveryKind != telegram.KindDocument {
			t.Fatalf("%s delivery=%q, want document", ext, rawRes.DeliveryKind)
		}
	}
}

func TestProbeCorruptContainersDegradeCleanly(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	for _, name := range []string{"broken.mp4", "broken.mkv", "broken.mp3", "broken.flac", "broken.wav", "broken.epub", "broken.cbz"} {
		p := filepath.Join(dir, name)
		payload := []byte("corrupt-truncated-header-bytes")
		if err := os.WriteFile(p, payload, 0o644); err != nil {
			t.Fatal(err)
		}
		before := fileHash(t, p)
		res, err := mediaprobe.Probe(ctx, p, mediaprobe.Options{})
		if err != nil {
			t.Fatalf("%s returned error %v, want graceful degradation", name, err)
		}
		if fileHash(t, p) != before {
			t.Fatalf("%s modified source bytes", name)
		}
		if res.DeliveryKind != telegram.KindDocument {
			t.Fatalf("%s delivery=%q, want document fallback", name, res.DeliveryKind)
		}
	}
}
