//go:build gui

package main

import (
	"runtime"
	"testing"
)

func TestUpdatesSupported(t *testing.T) {
	t.Run("no appimage", func(t *testing.T) {
		t.Setenv("APPIMAGE", "")
		want := runtime.GOOS != "linux"
		if got := updatesSupported(); got != want {
			t.Fatalf("updatesSupported() = %v, want %v", got, want)
		}
	})
	t.Run("appimage set", func(t *testing.T) {
		t.Setenv("APPIMAGE", "/tmp/td-gui.AppImage")
		if !updatesSupported() {
			t.Fatal("updatesSupported() = false inside an AppImage")
		}
	})
}
