package app

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func buildProbeJPEG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.SetRGBA(x, y, color.RGBA{R: uint8(x % 256), G: uint8(y % 256), B: 100, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 80}); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func buildProbeMP4(faststart bool, width, height uint16, durationSec uint32) []byte {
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
	mdat := box("mdat", []byte("probe-payload"))
	if faststart {
		return bytes.Join([][]byte{ftyp, moov, mdat}, nil)
	}
	return bytes.Join([][]byte{ftyp, mdat, moov}, nil)
}

func TestE2EProbeOfflineJSONAndFlags(t *testing.T) {
	bin := buildBinary(t)
	dir := t.TempDir()

	// Completely isolated environment with NO config, NO db, NO session, NO TD_FAKE_TELEGRAM!
	isolatedEnv := []string{
		"HOME=" + dir,
		"PATH=" + os.Getenv("PATH"),
		"TD_CONFIG=" + filepath.Join(dir, "nonexistent-config.toml"),
		"TD_DB=" + filepath.Join(dir, "nonexistent.db"),
		"TD_SESSION=" + filepath.Join(dir, "nonexistent-session.json"),
	}

	mediaDir := filepath.Join(dir, "media")
	if err := os.MkdirAll(mediaDir, 0o755); err != nil {
		t.Fatal(err)
	}
	posterPath := filepath.Join(mediaDir, "poster.jpg")
	if err := os.WriteFile(posterPath, buildProbeJPEG(t, 640, 960), 0o644); err != nil {
		t.Fatal(err)
	}
	filmPath := filepath.Join(mediaDir, "Film (2024).mp4")
	if err := os.WriteFile(filmPath, buildProbeMP4(false, 1920, 1080, 5400), 0o644); err != nil {
		t.Fatal(err)
	}

	runOffline := func(args ...string) (string, string, error) {
		c := exec.Command(bin, args...)
		c.Env = isolatedEnv
		var stdout, stderr bytes.Buffer
		c.Stdout = &stdout
		c.Stderr = &stderr
		err := c.Run()
		return stdout.String(), stderr.String(), err
	}

	stdout, stderr, err := runOffline("probe", filmPath, "--profile", "video", "--hash", "--json")
	if err != nil {
		t.Fatalf("td probe failed: %v\nstdout=%s\nstderr=%s", err, stdout, stderr)
	}
	var env struct {
		OK   bool `json:"ok"`
		Data struct {
			Profile string `json:"profile"`
			Items   []struct {
				Source   string `json:"source"`
				Kind     string `json:"kind"`
				Size     int64  `json:"size"`
				Hash     string `json:"hash"`
				Delivery struct {
					As                string `json:"as"`
					SupportsStreaming bool   `json:"supports_streaming"`
					PartCount         int    `json:"part_count"`
					Carrier           string `json:"carrier"`
					ThumbSource       string `json:"thumb_source"`
				} `json:"delivery"`
				Metadata struct {
					Width           int     `json:"width"`
					Height          int     `json:"height"`
					DurationSeconds float64 `json:"duration_seconds"`
					FastStart       *bool   `json:"faststart"`
				} `json:"metadata"`
				CaptionPreview struct {
					Visible    string `json:"visible"`
					Collapsed  string `json:"collapsed"`
					UTF16Units int    `json:"utf16_units"`
				} `json:"caption_preview"`
				Hints []string `json:"hints"`
			} `json:"items"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(stdout), &env); err != nil {
		t.Fatalf("unmarshal probe envelope: %v\nraw=%s", err, stdout)
	}
	if !env.OK || env.Data.Profile != "video" || len(env.Data.Items) != 1 {
		t.Fatalf("unexpected probe response: %+v", env)
	}
	it := env.Data.Items[0]
	if it.Kind != "video" || it.Delivery.As != "video" || it.Delivery.SupportsStreaming || it.Delivery.PartCount != 1 || it.Delivery.Carrier != "channel" {
		t.Fatalf("unexpected delivery: %+v", it.Delivery)
	}
	if it.Delivery.ThumbSource != posterPath {
		t.Fatalf("thumb_source = %q, want %q", it.Delivery.ThumbSource, posterPath)
	}
	if it.Metadata.Width != 1920 || it.Metadata.Height != 1080 || it.Metadata.DurationSeconds != 5400 || it.Metadata.FastStart == nil || *it.Metadata.FastStart {
		t.Fatalf("unexpected metadata: %+v", it.Metadata)
	}
	if !strings.HasPrefix(it.Hash, "blake3:") {
		t.Fatalf("hash = %q, want blake3 prefix", it.Hash)
	}
	if !strings.Contains(it.CaptionPreview.Visible, "Film (2024)") || !strings.Contains(it.CaptionPreview.Visible, "[1080p]") {
		t.Fatalf("caption visible = %q", it.CaptionPreview.Visible)
	}
	if !strings.Contains(it.CaptionPreview.Collapsed, "1920x1080") || it.CaptionPreview.UTF16Units <= 0 {
		t.Fatalf("caption collapsed = %+v", it.CaptionPreview)
	}
	if !strings.Contains(strings.Join(it.Hints, "\n"), "faststart: false") {
		t.Fatalf("hints = %v, want faststart: false", it.Hints)
	}

	// Recursive directory probe works offline too.
	stdoutRec, stderrRec, err := runOffline("probe", "-r", mediaDir, "--json")
	if err != nil {
		t.Fatalf("td probe -r failed: %v\nstdout=%s\nstderr=%s", err, stdoutRec, stderrRec)
	}
	var envRec map[string]any
	if err := json.Unmarshal([]byte(stdoutRec), &envRec); err != nil {
		t.Fatal(err)
	}
	itemsRec := envRec["data"].(map[string]any)["items"].([]any)
	if len(itemsRec) != 2 {
		t.Fatalf("recursive probe items = %d, want 2", len(itemsRec))
	}

	// Directory without -r fails with ERR_USAGE (exit 2).
	stdoutErr, _, err := runOffline("probe", mediaDir, "--json")
	if err == nil {
		t.Fatalf("expected error for dir without -r, got stdout=%s", stdoutErr)
	}
	if !strings.Contains(stdoutErr, "ERR_USAGE") {
		t.Fatalf("expected ERR_USAGE, got %s", stdoutErr)
	}

	// Invalid profile fails with ERR_USAGE (exit 2).
	stdoutProf, _, err := runOffline("probe", filmPath, "--profile", "bogus", "--json")
	if err == nil || !strings.Contains(stdoutProf, "ERR_USAGE") {
		t.Fatalf("expected ERR_USAGE for bogus profile, got err=%v stdout=%s", err, stdoutProf)
	}

	// Missing path fails with ERR_LOCAL_NOT_FOUND.
	stdoutMiss, _, err := runOffline("probe", filepath.Join(dir, "missing.mp4"), "--json")
	if err == nil || !strings.Contains(stdoutMiss, "ERR_LOCAL_NOT_FOUND") {
		t.Fatalf("expected ERR_LOCAL_NOT_FOUND, got err=%v stdout=%s", err, stdoutMiss)
	}
}
