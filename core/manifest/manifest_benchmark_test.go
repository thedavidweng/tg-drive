package manifest

import (
	"strconv"
	"strings"
	"testing"
)

func BenchmarkUTF16UnitsASCII(b *testing.B) {
	s := strings.Repeat("ascii path segment/", 32)
	for b.Loop() {
		_ = UTF16Units(s)
	}
}

func BenchmarkUTF16UnitsUnicode(b *testing.B) {
	s := strings.Repeat("文件😀/", 32)
	for b.Loop() {
		_ = UTF16Units(s)
	}
}

func BenchmarkTruncateUTF16(b *testing.B) {
	s := strings.Repeat("a😀bc", 128)
	for b.Loop() {
		_ = TruncateUTF16(s, 300)
	}
}

func BenchmarkParseCompact(b *testing.B) {
	line := RenderCompact(FileMeta{
		CanonicalPath: "/photos/2024/beach.jpg",
		DisplayName:   "beach.jpg",
		Size:          123456,
		Hash:          "blake3:" + strings.Repeat("ab", 32),
		MIME:          "image/jpeg",
	})
	for b.Loop() {
		if _, err := ParseCompact(line); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkParseAlbumReply(b *testing.B) {
	m := AlbumMeta{GroupedID: 123456789}
	for i := 1; i <= 10; i++ {
		m.Files = append(m.Files, AlbumFile{
			MessageID:     i,
			CanonicalPath: "/album/file" + strconv.Itoa(i) + ".jpg",
			DisplayName:   "file.jpg",
			Size:          123456,
			Hash:          "blake3:" + strings.Repeat("ab", 32),
			MIME:          "image/jpeg",
		})
	}
	text := RenderAlbumReply(m)
	for b.Loop() {
		if _, err := ParseAlbumReply(text); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkSplitHumanAndMachine(b *testing.B) {
	s := strings.Repeat("human line\n", 64) + "td:v1 p=abc n=def s=1"
	for b.Loop() {
		_ = SplitHumanAndMachine(s)
	}
}
