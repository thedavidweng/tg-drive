package sqlitestore

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/thedavidweng/tg-drive/core/manifest"
	"github.com/thedavidweng/tg-drive/core/pathcodec"
	"github.com/thedavidweng/tg-drive/core/ports"
)

func benchRequests(n int) []ports.FileIndexRequest {
	reqs := make([]ports.FileIndexRequest, 0, n)
	for i := 0; i < n; i++ {
		path := fmt.Sprintf("/photos/2024/album/img%04d.jpg", i)
		tags, slugMaps, err := pathcodec.GenerateChain(path+"/x", map[string]string{})
		if err != nil {
			panic(err)
		}
		_ = tags
		reqs = append(reqs, ports.FileIndexRequest{
			ChannelRowID:  1,
			MessageID:     i + 1,
			ManifestMsgID: i + 1,
			Meta: manifest.FileMeta{
				CanonicalPath: path,
				DisplayName:   fmt.Sprintf("img%04d.jpg", i),
				Size:          1000,
			},
			SlugMaps:      slugMaps,
			Tags:          []string{"#td_a", "#td_a_b"},
			SetUploadedAt: true,
			Now:           "2026-01-01T00:00:00Z",
		})
	}
	return reqs
}

func BenchmarkIndexBatch(b *testing.B) {
	path := filepath.Join(b.TempDir(), "bench.db")
	d, err := Open(path)
	if err != nil {
		b.Fatal(err)
	}
	defer func() { _ = d.Close() }()
	if _, err := d.Raw().Exec(`insert into accounts(id,tg_user_id,created_at,updated_at) values(1,'u','now','now');
		insert into channels(id,account_id,tg_channel_id,title,root_local_path,created_at,updated_at) values(1,1,'c','t','/tmp','now','now')`); err != nil {
		b.Fatal(err)
	}
	reqs := benchRequests(50)
	ctx := context.Background()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		b.StopTimer()
		_, _ = d.Raw().Exec(`delete from files; delete from path_tags; delete from path_segment_slugs; delete from nodes`)
		b.StartTimer()
		if err := d.IndexBatch(ctx, reqs); err != nil {
			b.Fatal(err)
		}
	}
}
