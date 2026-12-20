package service

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/thedavidweng/tg-drive/adapters/native/sqlitestore"
	"github.com/thedavidweng/tg-drive/core/fsmodel"
	"github.com/thedavidweng/tg-drive/core/telegram"
	"github.com/thedavidweng/tg-drive/core/telegram/fake"
	"github.com/thedavidweng/tg-drive/internal/config"
)

func benchmarkApp(b *testing.B) *App {
	b.Helper()
	dir := b.TempDir()
	cfg := config.Defaults()
	cfg.Storage.DBPath = filepath.Join(dir, "bench.db")
	database, err := sqlitestore.Open(cfg.Storage.DBPath)
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = database.Close() })
	tg := fake.New()
	tg.SetCredentials("12345", "")
	app := &App{Cfg: cfg, DB: database, TG: tg}
	ctx := context.Background()
	if _, err := tg.Login(ctx, 1, "hash", "+1000", func(telegram.CodePrompt) (string, error) { return "12345", nil }, func() (string, error) { return "", nil }, telegram.LoginOptions{}); err != nil {
		b.Fatal(err)
	}
	if _, err := app.InitRoot(ctx, b.TempDir(), "Bench Channel", "Bench Channel", ""); err != nil {
		b.Fatal(err)
	}
	var channelID int64
	if err := database.Raw().QueryRow(`select id from channels order by id limit 1`).Scan(&channelID); err != nil {
		b.Fatal(err)
	}
	tx, err := database.Raw().Begin()
	if err != nil {
		b.Fatal(err)
	}
	for d := 0; d < 200; d++ {
		dirPath := fmt.Sprintf("/dir%03d", d)
		dirName := fmt.Sprintf("dir%03d", d)
		if _, err := tx.Exec(`insert into nodes(channel_id,canonical_path,parent_path,display_name,type,created_at,updated_at) values(?,?,?,?,'dir','now','now')`, channelID, dirPath, "/", dirName); err != nil {
			b.Fatal(err)
		}
		for f := 0; f < 25; f++ {
			fileName := fmt.Sprintf("file%02d.txt", f)
			filePath := dirPath + "/" + fileName
			if _, err := tx.Exec(`insert into files(channel_id,canonical_path,display_name,size,status,updated_at) values(?,?,?,128,'active','now')`, channelID, filePath, fileName); err != nil {
				b.Fatal(err)
			}
		}
	}
	if err := tx.Commit(); err != nil {
		b.Fatal(err)
	}
	return app
}

func BenchmarkListDir(b *testing.B) {
	app := benchmarkApp(b)
	ctx := context.Background()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		entries, err := app.ListDir(ctx, "/dir100")
		if err != nil {
			b.Fatal(err)
		}
		if len(entries) != 25 {
			b.Fatalf("entries = %d", len(entries))
		}
	}
}

func BenchmarkTree(b *testing.B) {
	app := benchmarkApp(b)
	ctx := context.Background()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		nodes, err := app.Tree(ctx, "/", 0)
		if err != nil {
			b.Fatal(err)
		}
		if len(nodes) != 200 {
			b.Fatalf("nodes = %d", len(nodes))
		}
	}
}

func moveBenchmarkActivePaths() []fsmodel.ActivePath {
	active := make([]fsmodel.ActivePath, 0, 5201)
	active = append(active, fsmodel.ActivePath{Canonical: "/src", IsDir: true})
	for i := 0; i < 200; i++ {
		active = append(active, fsmodel.ActivePath{Canonical: fmt.Sprintf("/src/file%04d.txt", i)})
	}
	for i := 0; i < 5000; i++ {
		active = append(active, fsmodel.ActivePath{Canonical: fmt.Sprintf("/other/file%04d.txt", i)})
	}
	return active
}

func BenchmarkMoveDirectoryConflictCheck(b *testing.B) {
	active := moveBenchmarkActivePaths()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		scan := scanDirectoryMove("/src", "/dst", active)
		destinations, err := scan.destinations("/src", "/dst")
		if err != nil {
			b.Fatal(err)
		}
		if len(destinations) != 200 {
			b.Fatalf("destinations = %d", len(destinations))
		}
	}
}
