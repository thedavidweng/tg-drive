package sqlitestore

import (
	"context"
	"database/sql"
	"strconv"
	"strings"

	"github.com/thedavidweng/tg-drive/core/ports"
)

var _ ports.FileIndex = (*DB)(nil)

type indexStmts struct {
	insertFile *sql.Stmt
	updateFile *sql.Stmt
	deleteTags *sql.Stmt
	insertTag  *sql.Stmt
	insertSlug *sql.Stmt
	insertNode *sql.Stmt
}

func prepareIndexStmts(ctx context.Context, tx *sql.Tx) (_ *indexStmts, err error) {
	stmts := &indexStmts{}
	defer func() {
		if err != nil {
			stmts.close()
		}
	}()
	if stmts.insertFile, err = tx.PrepareContext(ctx, `
		insert into files(channel_id,message_id,manifest_message_id,manifest_chat_tg_id,canonical_path,display_name,size,content_hash,mime,status,uploaded_at,updated_at)
		values(?,?,?,?,?,?,?,?,?,'active',?,?)`); err != nil {
		return nil, err
	}
	if stmts.updateFile, err = tx.PrepareContext(ctx, `
		update files set status='active', message_id=?, manifest_message_id=?, manifest_chat_tg_id=?, canonical_path=?, display_name=?, size=?, content_hash=?, mime=?, node_id=null, uploaded_at = case when ? then ? else uploaded_at end, updated_at=?
		where id=?`); err != nil {
		return nil, err
	}
	if stmts.deleteTags, err = tx.PrepareContext(ctx, `delete from path_tags where file_id=?`); err != nil {
		return nil, err
	}
	if stmts.insertTag, err = tx.PrepareContext(ctx, `insert into path_tags(file_id,tag,depth) values(?,?,?)`); err != nil {
		return nil, err
	}
	if stmts.insertSlug, err = tx.PrepareContext(ctx, `insert or ignore into path_segment_slugs(channel_id,parent_canonical_path,segment,slug,hash_len,created_at) values(?,?,?,?,?,?)`); err != nil {
		return nil, err
	}
	if stmts.insertNode, err = tx.PrepareContext(ctx, `insert or ignore into nodes(channel_id,canonical_path,parent_path,display_name,type,derived,created_at,updated_at) values(?,?,?,?,'dir',1,?,?)`); err != nil {
		return nil, err
	}
	return stmts, nil
}

func (s *indexStmts) close() {
	for _, stmt := range []*sql.Stmt{s.insertFile, s.updateFile, s.deleteTags, s.insertTag, s.insertSlug, s.insertNode} {
		if stmt != nil {
			_ = stmt.Close()
		}
	}
}

// Index writes or updates a file record with its slug map, path tags, and
// derived directory nodes.
func (d *DB) Index(ctx context.Context, req ports.FileIndexRequest) (int64, error) {
	var fileID int64
	err := d.WithTx(ctx, func(tx *sql.Tx) error {
		stmts, err := prepareIndexStmts(ctx, tx)
		if err != nil {
			return err
		}
		defer stmts.close()
		fileID, err = indexTx(ctx, tx, req, stmts, nil)
		return err
	})
	return fileID, err
}

// IndexBatch applies several index requests in one transaction. Statements
// are prepared once per transaction and SlugMaps plus derived directory
// nodes are deduplicated across the batch, since insert-or-ignore of a row
// already written in the same transaction is a no-op.
func (d *DB) IndexBatch(ctx context.Context, reqs []ports.FileIndexRequest) error {
	return d.WithTx(ctx, func(tx *sql.Tx) error {
		stmts, err := prepareIndexStmts(ctx, tx)
		if err != nil {
			return err
		}
		defer stmts.close()

		seenSlugs := map[string]bool{}
		seenNodes := map[string]bool{}
		for _, req := range reqs {
			slugMaps := req.SlugMaps[:0]
			for _, sm := range req.SlugMaps {
				key := sm.ParentCanonical + "|" + sm.Segment
				if !seenSlugs[key] {
					seenSlugs[key] = true
					slugMaps = append(slugMaps, sm)
				}
			}
			req.SlugMaps = slugMaps
			if _, err := indexTx(ctx, tx, req, stmts, seenNodes); err != nil {
				return err
			}
		}
		return nil
	})
}

func indexTx(ctx context.Context, tx *sql.Tx, req ports.FileIndexRequest, stmts *indexStmts, seenNodes map[string]bool) (int64, error) {
	if req.ReplaceFileID > 0 {
		if err := retireTx(ctx, tx, req.ReplaceFileID, "superseded", req.Now); err != nil {
			return 0, err
		}
	}

	mfID := sql.NullInt64{}
	if req.ManifestMsgID > 0 {
		mfID = sql.NullInt64{Int64: int64(req.ManifestMsgID), Valid: true}
	}

	var fileID int64
	if req.FileID > 0 {
		uploadedAtCase := 0
		if req.SetUploadedAt {
			uploadedAtCase = 1
		}
		_, err := stmts.updateFile.ExecContext(ctx,
			req.MessageID, mfID, req.ManifestChatID, req.Meta.CanonicalPath, req.Meta.DisplayName, req.Meta.Size, req.Meta.Hash, req.Meta.MIME, uploadedAtCase, req.Now, req.Now, req.FileID)
		if err != nil {
			return 0, err
		}
		fileID = req.FileID
	} else {
		var uploadedAt any
		if req.SetUploadedAt {
			uploadedAt = req.Now
		}
		res, err := stmts.insertFile.ExecContext(ctx,
			req.ChannelRowID, req.MessageID, mfID, req.ManifestChatID, req.Meta.CanonicalPath, req.Meta.DisplayName, req.Meta.Size, req.Meta.Hash, req.Meta.MIME, uploadedAt, req.Now)
		if err != nil {
			return 0, err
		}
		id, err := res.LastInsertId()
		if err != nil {
			return 0, err
		}
		fileID = id
	}

	if req.FileID > 0 {
		if _, err := stmts.deleteTags.ExecContext(ctx, fileID); err != nil {
			return 0, err
		}
	}
	for i, tag := range req.Tags {
		if _, err := stmts.insertTag.ExecContext(ctx, fileID, tag, i); err != nil {
			return 0, err
		}
	}
	for _, sm := range req.SlugMaps {
		if _, err := stmts.insertSlug.ExecContext(ctx, req.ChannelRowID, sm.ParentCanonical, sm.Segment, sm.Slug, sm.HashLen, req.Now); err != nil {
			return 0, err
		}
	}

	path := req.Meta.CanonicalPath
	for {
		slash := strings.LastIndexByte(path, '/')
		if slash <= 0 {
			break
		}
		anc := path[:slash]
		if seenNodes != nil {
			key := strconv.FormatInt(req.ChannelRowID, 10) + "|" + anc
			if seenNodes[key] {
				break
			}
			seenNodes[key] = true
		}
		ancSlash := strings.LastIndexByte(anc, '/')
		parent := "/"
		if ancSlash > 0 {
			parent = anc[:ancSlash]
		}
		if _, err := stmts.insertNode.ExecContext(ctx, req.ChannelRowID, anc, parent, anc[ancSlash+1:], req.Now, req.Now); err != nil {
			return 0, err
		}
		path = anc
	}
	return fileID, nil
}
