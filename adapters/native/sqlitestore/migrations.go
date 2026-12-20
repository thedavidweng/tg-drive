package sqlitestore

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	apperr "github.com/thedavidweng/tg-drive/core/errors"
)

const schemaSQL = `
create table if not exists schema_version (
  version integer primary key,
  applied_at text not null
);

create table if not exists accounts (
  id integer primary key,
  tg_user_id text not null unique,
  phone text,
  display_name text,
  created_at text not null,
  updated_at text not null
);

create table if not exists channels (
  id integer primary key,
  account_id integer not null references accounts(id),
  tg_channel_id text not null,
  access_hash text,
  title text not null,
  username text,
  invite_link text,
  root_local_path text not null,
  root_remote_path text not null default '/',
  strategy text not null default 'single',
  discussion_tg_channel_id text not null default '',
  discussion_access_hash text not null default '',
  discussion_title text not null default '',
  created_at text not null,
  updated_at text not null,
  unique(account_id, tg_channel_id)
);

create table if not exists nodes (
  id integer primary key,
  channel_id integer not null references channels(id),
  canonical_path text not null,
  parent_path text,
  display_name text not null,
  type text not null check(type in ('dir', 'file')),
  derived integer not null default 1,
  ephemeral integer not null default 0,
  created_at text not null,
  updated_at text not null,
  unique(channel_id, canonical_path)
);

create table if not exists files (
  id integer primary key,
  channel_id integer not null references channels(id),
  node_id integer references nodes(id) on delete set null,
  message_id integer,
  manifest_message_id integer,
  manifest_chat_tg_id text not null default '',
  canonical_path text not null,
  display_name text not null,
  original_local_path text,
  size integer,
  content_hash text,
  mime text,
  caption_version integer not null default 1,
  status text not null check(status in ('pending', 'active', 'deleted', 'superseded', 'missing', 'invalid', 'orphaned')),
  uploaded_at text,
  updated_at text not null
);

create table if not exists path_segment_slugs (
  id integer primary key,
  channel_id integer not null references channels(id),
  parent_canonical_path text not null,
  segment text not null,
  slug text not null,
  hash_len integer not null,
  created_at text not null,
  unique(channel_id, parent_canonical_path, segment),
  unique(channel_id, parent_canonical_path, slug)
);

create table if not exists path_tags (
  id integer primary key,
  file_id integer not null references files(id) on delete cascade,
  tag text not null,
  depth integer not null,
  unique(file_id, tag)
);

create table if not exists operation_locks (
  key text primary key,
  owner_token text not null,
  acquired_at text not null,
  expires_at text not null
);

create table if not exists scan_state (
  id integer primary key,
  channel_id integer not null references channels(id),
  last_scanned_message_id integer,
  last_full_scan_at text,
  checkpoint_message_id integer,
  full_scan_started_at text,
  discussion_last_scanned_message_id integer,
  updated_at text not null,
  unique(channel_id)
);

create table if not exists scan_errors (
  id integer primary key,
  channel_id integer not null references channels(id),
  message_id integer,
  error_code text not null,
  error_message text not null,
  raw_excerpt text,
  status text not null check(status in ('pending', 'resolved')),
  first_seen_at text not null,
  last_seen_at text not null,
  resolved_at text,
  unique(channel_id, message_id, error_code)
);

create table if not exists upload_progress (
  key text primary key,
  file_id integer not null references files(id) on delete cascade,
  telegram_file_id integer not null default 0,
  content_hash text,
  part_size integer not null,
  total_parts integer not null,
  total_bytes integer not null,
  confirmed_parts text not null,
  confirmed_bytes integer not null default 0,
  updated_at text not null
);

create unique index if not exists idx_files_active_path
  on files(channel_id, canonical_path)
  where status = 'active';

create unique index if not exists idx_files_pending_path
  on files(channel_id, canonical_path)
  where status = 'pending';

create unique index if not exists idx_files_channel_message
  on files(channel_id, message_id)
  where message_id is not null;

create index if not exists idx_nodes_channel_parent on nodes(channel_id, parent_path);
create index if not exists idx_nodes_channel_type on nodes(channel_id, type);
create index if not exists idx_files_channel_status on files(channel_id, status);
create index if not exists idx_files_channel_path on files(channel_id, canonical_path);
create index if not exists idx_path_tags_tag on path_tags(tag);
create index if not exists idx_scan_errors_status on scan_errors(channel_id, status);
`

func (d *DB) init() error {
	ctx := context.Background()
	conn, err := d.sql.Conn(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()
	// SQLite's generalized ALTER TABLE procedure requires FK enforcement
	// off before BEGIN while replacing a referenced parent table. No other
	// connection is exposed until migration and the integrity check finish.
	if _, err := conn.ExecContext(ctx, `pragma foreign_keys=off`); err != nil {
		return err
	}
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	before, err := currentVersion(ctx, tx)
	if err != nil {
		return apperr.Wrap(apperr.ErrDB, "read schema version", err)
	}
	if err := applyMigrations(ctx, tx); err != nil {
		return err
	}
	if before < migrations[len(migrations)-1].version {
		if err := checkMigrationForeignKeys(ctx, tx); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	_, err = conn.ExecContext(ctx, `pragma foreign_keys=on`)
	return err
}

func checkMigrationForeignKeys(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, `pragma foreign_key_check`)
	if err != nil {
		return err
	}
	invalid := rows.Next()
	checkErr := rows.Err()
	_ = rows.Close()
	if checkErr != nil {
		return checkErr
	}
	if invalid {
		return apperr.New(apperr.ErrDB, "migration would leave invalid foreign keys")
	}
	return nil
}

// migration is one versioned schema step. Each migration runs in a single
// transaction together with its schema_version row, so a database can never
// be left half-migrated.
type migration struct {
	version int
	// stmts are executed in order. The baseline is idempotent (create if not
	// exists) so fresh databases converge through the same steps.
	stmts []string
	// run handles migrations whose SQL depends on the shape left by a
	// pre-release database with colliding version numbers.
	run func(context.Context, *sql.Tx) error
}

// Pre-release the schema was squashed instead of accumulated. Some local
// databases already recorded versions 2/3 for an earlier schema without
// Transfers. Migration 4 repairs that collision while retaining their
// indexed files and bindings (ADR 0039).
var migrations = []migration{
	{version: 1, stmts: []string{schemaSQL}},
	{version: 2, stmts: []string{transfersSQL}},
	// Old version-2 databases can lack transfers entirely.
	{version: 3, stmts: []string{transfersSQL, transfersFailedItemsSQL}},
	// Older version-3 databases skipped both Transfer migrations.
	{version: 4, run: repairTransferSchema},
	{version: 5, stmts: []string{directoryDeleteProgressSQL}},
	{version: 6, stmts: []string{directoryMoveProgressSQL}},
	{version: 7, stmts: []string{forumRootsSQL}},
	{version: 8, stmts: []string{watchCheckpointsSQL}},
}

// repairTransferSchema converges both pre-Transfer and current v3 databases
// without resetting their channel bindings or file index. It runs in the
// same transaction as the new schema_version row.
func repairTransferSchema(ctx context.Context, tx *sql.Tx) error {
	if _, err := tx.ExecContext(ctx, transfersSQL); err != nil {
		return err
	}
	var hasTable int
	if err := tx.QueryRowContext(ctx,
		`select count(*) from sqlite_master where type='table' and name='transfers'`,
	).Scan(&hasTable); err != nil {
		return err
	}
	if hasTable == 0 {
		return fmt.Errorf("transfer table missing after creation")
	}
	var hasFailedItems int
	if err := tx.QueryRowContext(ctx,
		`select count(*) from pragma_table_info('transfers') where name='items_failed'`,
	).Scan(&hasFailedItems); err != nil {
		return err
	}
	if hasFailedItems == 0 {
		_, err := tx.ExecContext(ctx, transfersFailedItemsSQL)
		return err
	}
	return nil
}

// currentVersion reports the highest applied schema version, 0 for a fresh
// database. Runs inside the migration transaction.
func currentVersion(ctx context.Context, tx *sql.Tx) (int, error) {
	var hasTable int
	if err := tx.QueryRowContext(ctx, `
		select count(*) from sqlite_master where type='table' and name='schema_version'`).Scan(&hasTable); err != nil {
		return 0, err
	}
	if hasTable == 0 {
		return 0, nil
	}
	var v int
	err := tx.QueryRowContext(ctx, `select coalesce(max(version),0) from schema_version`).Scan(&v)
	return v, err
}

func applyMigrations(ctx context.Context, tx *sql.Tx) error {
	current, err := currentVersion(ctx, tx)
	if err != nil {
		return apperr.Wrap(apperr.ErrDB, "read schema version", err)
	}
	now := time.Now().UTC().Format(time.RFC3339)
	for _, m := range migrations {
		if m.version <= current {
			continue
		}
		for _, stmt := range m.stmts {
			if _, err := tx.ExecContext(ctx, stmt); err != nil {
				return apperr.Wrap(apperr.ErrDB, fmt.Sprintf("apply migration %d", m.version), err)
			}
		}
		if m.run != nil {
			if err := m.run(ctx, tx); err != nil {
				return apperr.Wrap(apperr.ErrDB, fmt.Sprintf("apply migration %d", m.version), err)
			}
		}
		if _, err := tx.ExecContext(ctx, `insert into schema_version(version, applied_at) values(?,?)`, m.version, now); err != nil {
			return apperr.Wrap(apperr.ErrDB, "record schema version", err)
		}
	}
	return nil
}
