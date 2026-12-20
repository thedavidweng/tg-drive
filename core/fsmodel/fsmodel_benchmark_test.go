package fsmodel

import (
	"strings"
	"testing"
)

func BenchmarkNormalizeCanonicalPathASCIIAlreadyCanonical(b *testing.B) {
	s := "/" + strings.Repeat("segment/", 32) + "file.txt"
	for b.Loop() {
		if _, err := NormalizeCanonicalPath(s); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkNormalizeCanonicalPathUnicode(b *testing.B) {
	s := "/" + strings.Repeat("文件/", 16) + "名字.txt"
	for b.Loop() {
		if _, err := NormalizeCanonicalPath(s); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkAncestorPathsDeep(b *testing.B) {
	p := "/"
	for i := 0; i < 64; i++ {
		p += "segment/"
	}
	p += "file.txt"
	for b.Loop() {
		_ = AncestorPaths(p)
	}
}

func BenchmarkDeriveDirectoryNodes(b *testing.B) {
	paths := make([]string, 64)
	for i := range paths {
		p := "/root"
		for j := 0; j < 24; j++ {
			p += "/segment"
		}
		paths[i] = p + "/file.txt"
	}
	for b.Loop() {
		_ = DeriveDirectoryNodes(paths)
	}
}

func BenchmarkPathIndexCheckConflict(b *testing.B) {
	active := make([]ActivePath, 64)
	for i := range active {
		p := "/root"
		for j := 0; j < 24; j++ {
			p += "/segment"
		}
		active[i] = ActivePath{Canonical: p + "/file.txt"}
	}
	idx := NewPathIndex(active)
	dest := strings.Repeat("/segment", 24) + "/new.txt"
	for b.Loop() {
		if err := idx.CheckConflict(dest, false); err != nil {
			b.Fatal(err)
		}
	}
}
