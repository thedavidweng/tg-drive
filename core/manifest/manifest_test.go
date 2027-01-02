package manifest

import (
	"strings"
	"testing"
)

func TestUTF16Units(t *testing.T) {
	cases := []struct {
		s    string
		want int
	}{
		{"hello", 5},
		{"你好", 2},
		{"😀", 2},
		{"a😀b", 4},
	}
	for _, tc := range cases {
		if got := UTF16Units(tc.s); got != tc.want {
			t.Errorf("UTF16Units(%q) = %d, want %d", tc.s, got, tc.want)
		}
	}
}

// Legacy carrier only (ADR 0018): deep paths overflow the caption budget,
// so the machine record falls back to a td-manifest:v1 reply.

// ADR 0018: captions are human-only; machine text never rides on them.

func TestTruncateUTF16KeepsRuneBoundaries(t *testing.T) {
	if got := TruncateUTF16("a😀bc", 4); got != "a😀…" {
		t.Fatalf("truncate = %q, want %q", got, "a😀…")
	}
	if got := TruncateUTF16("😀x", 2); got != "" {
		t.Fatalf("truncate without room = %q, want empty", got)
	}
	if got := TruncateUTF16("short", 20); got != "short" {
		t.Fatalf("unchanged string = %q", got)
	}
}

func TestManifestReplyFitsTextBudget(t *testing.T) {
	tags := make([]string, 40)
	for i := range tags {
		tags[i] = "#td_" + strings.Repeat("segxxxxxxxx", i+1)
	}
	m := FileMeta{
		DisplayName:   "f.bin",
		CanonicalPath: "/a/b/c/f.bin",
		Size:          1,
		Hash:          "blake3:" + strings.Repeat("ab", 32),
		MIME:          "application/octet-stream",
		Tags:          tags,
	}
	reply := RenderManifestReplyFitting(m, DefaultTextBudget, DefaultMargin)
	if !FitsTelegramText(reply, DefaultTextBudget, DefaultMargin) {
		t.Fatalf("reply units=%d", UTF16Units(reply))
	}
	if !strings.Contains(reply, "p=") || !strings.Contains(reply, "n=") {
		t.Fatalf("required fields missing: %s", reply)
	}
	if !strings.Contains(reply, tags[0]) {
		t.Fatal("shallow tag dropped")
	}
}

func TestCaptionTooLong(t *testing.T) {
	m := FileMeta{
		DisplayName: strings.Repeat("x", 2000),
		Tags:        []string{"#tag"},
	}
	_, err := RenderCaption(m, DefaultCaptionBudget, DefaultMargin)
	if err == nil {
		t.Fatal("expected ERR_CAPTION_TOO_LONG")
	}
}

func TestParseRejectsMissingP(t *testing.T) {
	_, err := ParseCompact("td:v1 n=abc")
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestRenderRichCaptionTwoZoneCollapsedBlockquote(t *testing.T) {
	m := FileMeta{
		CanonicalPath: "/Movies/Sci-Fi/Film.2024.mkv",
		DisplayName:   "Film.2024.mkv",
		ParentHuman:   "Movies/Sci-Fi",
		Size:          5_368_600_000,
		Tags:          []string{"#td_movies", "#td_scifi"},
	}
	res, err := RenderRichCaption(m, "", CaptionDetails{
		Title:          "🎬 沙丘 Film (2024)",
		Qualifiers:     []string{"1080p"},
		PartCount:      3,
		Specs:          []string{"1920x1080 · 1h30m · h264 · 5.0 GiB"},
		SidecarSummary: "Sidecars in comments: 2 (.srt, .nfo)",
		RestoreHint:    "Restore: cat Film.2024.mkv.part* > Film.2024.mkv",
	}, DefaultCaptionBudget, DefaultMargin)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.Visible, "🎬 沙丘 Film (2024)") || !strings.Contains(res.Visible, "[1080p]") || !strings.Contains(res.Visible, "[3 parts]") {
		t.Fatalf("visible zone = %q", res.Visible)
	}
	if !strings.Contains(res.Collapsed, "1920x1080") || !strings.Contains(res.Collapsed, "cat Film.2024.mkv.part*") {
		t.Fatalf("collapsed zone = %q", res.Collapsed)
	}
	if strings.Contains(res.Caption, "/Movies/Sci-Fi") || strings.Contains(res.Caption, "#td_") {
		t.Fatalf("caption leaked internal path or #td_ tag: %q", res.Caption)
	}
	if len(res.Entities) != 1 {
		t.Fatalf("entities = %+v, want 1 collapsed blockquote", res.Entities)
	}
	ent := res.Entities[0]
	if ent.Type != "blockquote" || !ent.Collapsed {
		t.Fatalf("entity = %+v, want collapsed blockquote", ent)
	}
	wantOffset := UTF16Units(res.Visible) + 2 // "\n\n"
	wantLen := UTF16Units(res.Collapsed)
	if ent.Offset != wantOffset || ent.Length != wantLen {
		t.Fatalf("entity offset/len = %d/%d, want %d/%d", ent.Offset, ent.Length, wantOffset, wantLen)
	}
	if res.UTF16Units != UTF16Units(res.Caption) || res.UTF16Units > DefaultCaptionBudget-DefaultMargin {
		t.Fatalf("utf16_units = %d, caption units = %d, budget = %d", res.UTF16Units, UTF16Units(res.Caption), DefaultCaptionBudget-DefaultMargin)
	}
}

func TestRenderRichCaptionEnforcesZone1AndTotalUTF16Budgets(t *testing.T) {
	m := FileMeta{
		CanonicalPath: "/secret/internal/path/video.mp4",
		DisplayName:   "video.mp4",
		ParentHuman:   "secret/internal/path",
		Tags:          []string{"#td_secret"},
	}
	longTitle := strings.Repeat("🎬电影", 120) // 360 UTF-16 units (>256)
	longSpecs := strings.Repeat("1920x1080 · 🔊 ", 200)
	res, err := RenderRichCaption(m, "", CaptionDetails{
		Title:       longTitle,
		Qualifiers:  []string{"2160p"},
		Specs:       []string{longSpecs},
		RestoreHint: "cat a.part* > a",
	}, DefaultCaptionBudget, DefaultMargin)
	if err != nil {
		t.Fatal(err)
	}
	if got := UTF16Units(res.Visible); got > DefaultZone1Budget {
		t.Fatalf("zone 1 = %d UTF-16 units, want <= %d", got, DefaultZone1Budget)
	}
	if got := UTF16Units(res.Caption); got > DefaultCaptionBudget-DefaultMargin {
		t.Fatalf("total caption = %d UTF-16 units, want <= %d", got, DefaultCaptionBudget-DefaultMargin)
	}
	if len(res.Entities) != 1 || !res.Entities[0].Collapsed {
		t.Fatalf("entities = %+v", res.Entities)
	}
	ent := res.Entities[0]
	if ent.Offset+ent.Length != UTF16Units(res.Caption) {
		t.Fatalf("entity bounds %d+%d != total %d", ent.Offset, ent.Length, UTF16Units(res.Caption))
	}
	if strings.Contains(res.Caption, "/secret/internal") || strings.Contains(res.Caption, "#td_") {
		t.Fatalf("leaked internal path/tags: %q", res.Caption)
	}
}
