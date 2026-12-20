package transfer

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/thedavidweng/tg-drive/adapters/native/sqlitestore"
	"github.com/thedavidweng/tg-drive/internal/config"
	"github.com/thedavidweng/tg-drive/internal/service"
)

func benchmarkManager(b *testing.B) (*Manager, func()) {
	b.Helper()
	dir := b.TempDir()
	cfg := config.Defaults()
	cfg.Storage.DBPath = filepath.Join(dir, "index.db")
	db, err := sqlitestore.Open(cfg.Storage.DBPath)
	if err != nil {
		b.Fatal(err)
	}
	return New(&service.App{Cfg: cfg, DB: db}, Options{}), func() { _ = db.Close() }
}

func BenchmarkTrackerProgressThrottled(b *testing.B) {
	m, cleanup := benchmarkManager(b)
	defer cleanup()
	ctx := context.Background()
	now := time.Now().UTC()
	row := Transfer{ID: "benchmark-progress", Kind: KindUpload, Stage: StageUploading, CreatedAt: now, UpdatedAt: now}.row()
	row.OwnerToken = m.owner
	row.LeaseExpiresAt = formatTime(now.Add(time.Hour))
	if err := m.app.DB.InsertTransfer(ctx, row); err != nil {
		b.Fatal(err)
	}
	tr := &tracker{m: m, t: fromRow(row), ctx: ctx, written: now, lost: func() {}}
	p := service.Progress{Done: 1, Total: 2}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		tr.progress(p)
	}
}

func BenchmarkActiveStages(b *testing.B) {
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_ = activeStages()
	}
}

func BenchmarkListTransfers(b *testing.B) {
	m, cleanup := benchmarkManager(b)
	defer cleanup()
	ctx := context.Background()
	now := time.Now().UTC()
	for i := 0; i < 100; i++ {
		stage := StageQueued
		if i%2 == 0 {
			stage = StageUploading
		}
		row := Transfer{
			ID: fmt.Sprintf("benchmark-list-%03d", i), Kind: KindUpload, Stage: stage,
			CreatedAt: now.Add(time.Duration(i) * time.Second), UpdatedAt: now,
		}.row()
		row.OwnerToken = m.owner
		row.LeaseExpiresAt = formatTime(now.Add(time.Hour))
		if err := m.app.DB.InsertTransfer(ctx, row); err != nil {
			b.Fatal(err)
		}
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := m.List(ctx, Filter{}); err != nil {
			b.Fatal(err)
		}
	}
}
