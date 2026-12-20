package sqlitestore

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/thedavidweng/tg-drive/core/telegram"
)

func openBenchDB(b *testing.B) *DB {
	b.Helper()
	d, err := Open(filepath.Join(b.TempDir(), "bench.db"))
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = d.Close() })
	return d
}

func seedBenchChannel(b *testing.B, d *DB) {
	b.Helper()
	if _, err := d.Raw().Exec(`insert into accounts(id,tg_user_id,created_at,updated_at) values(1,'u','now','now');
		insert into channels(id,account_id,tg_channel_id,title,root_local_path,created_at,updated_at) values(1,1,'c','t','/tmp','now','now')`); err != nil {
		b.Fatal(err)
	}
}

func BenchmarkSaveUploadState(b *testing.B) {
	d := openBenchDB(b)
	seedBenchChannel(b, d)
	res, err := d.Raw().Exec(`insert into files(channel_id,canonical_path,display_name,status,updated_at) values(1,'/upload.bin','upload.bin','pending','now')`)
	if err != nil {
		b.Fatal(err)
	}
	fileID, err := res.LastInsertId()
	if err != nil {
		b.Fatal(err)
	}
	parts := make([]int, 64)
	for i := range parts {
		parts[i] = i
	}
	st := &telegram.UploadState{
		FileID:         99,
		ContentHash:    "blake3:bench",
		PartSize:       512 * 1024,
		TotalParts:     len(parts),
		TotalBytes:     int64(len(parts) * 512 * 1024),
		ConfirmedParts: parts,
		ConfirmedBytes: int64(len(parts) * 512 * 1024),
	}
	key := fmt.Sprintf("file:%d", fileID)
	ctx := context.Background()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if err := d.SaveUploadState(ctx, key, st); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkRunDirectoryGC(b *testing.B) {
	d := openBenchDB(b)
	seedBenchChannel(b, d)
	if _, err := d.Raw().Exec(`insert into files(channel_id,canonical_path,display_name,status,updated_at) values(1,'/active/keep.txt','keep.txt','active','now')`); err != nil {
		b.Fatal(err)
	}
	var insert strings.Builder
	insert.WriteString(`insert into nodes(channel_id,canonical_path,parent_path,display_name,type,derived,created_at,updated_at) values`)
	for i := 0; i < 250; i++ {
		if i > 0 {
			insert.WriteByte(',')
		}
		fmt.Fprintf(&insert, `(1,'/stale/dir%04d','/stale','dir%04d','dir',1,'now','now')`, i, i)
	}
	ctx := context.Background()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		b.StopTimer()
		if _, err := d.Raw().Exec(`delete from nodes`); err != nil {
			b.Fatal(err)
		}
		if _, err := d.Raw().Exec(insert.String()); err != nil {
			b.Fatal(err)
		}
		b.StartTimer()
		if err := d.RunDirectoryGC(ctx, 1); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkAcquireRenewLock(b *testing.B) {
	d := openBenchDB(b)
	ctx := context.Background()
	key := LockKey(1, "/bench")
	if err := d.AcquireLock(ctx, key, "owner", time.Minute); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if err := d.AcquireLock(ctx, key, "owner", time.Minute); err != nil {
			b.Fatal(err)
		}
		if err := d.RenewLock(ctx, key, "owner", time.Minute); err != nil {
			b.Fatal(err)
		}
	}
}
