package service

import (
	"context"
	"time"

	"github.com/thedavidweng/tg-drive/adapters/native/sessionlock"
	apperr "github.com/thedavidweng/tg-drive/core/errors"
)

// StatusResult reports auth, binding, and index health. Authenticated is nil
// when Telegram was unreachable. The index fields are nil until a channel is
// bound (Initialized false).
type StatusResult struct {
	Authenticated        *bool          `json:"authenticated,omitempty"`
	Channel              *BoundChannel  `json:"channel,omitempty"`
	ChannelID            string         `json:"channel_id,omitempty"`
	Channels             []BoundChannel `json:"channels"`
	DBPath               string         `json:"db_path"`
	DisplayName          *string        `json:"display_name,omitempty"`
	Files                map[string]int `json:"files,omitzero"`
	Initialized          bool           `json:"initialized"`
	LastFullScanAt       *string        `json:"last_full_scan_at,omitempty"`
	LastScanAt           *string        `json:"last_scan_at,omitempty"`
	LastScannedMessageID *int           `json:"last_scanned_message_id,omitempty"`
	Orphaned             *int           `json:"orphaned,omitempty"`
	ScanErrorsPending    *int           `json:"scan_errors_pending,omitempty"`
	StaleLocks           *int           `json:"stale_locks,omitempty"`
	StalePending         *int           `json:"stale_pending,omitempty"`
	UploadLimitBytes     *int64         `json:"upload_limit_bytes,omitempty"`
	UploadStates         *int           `json:"upload_states,omitempty"`
	UserID               int64          `json:"user_id,omitempty"`
	// SessionBusy reports that auth is unknown because another process holds
	// the Session lock, for human output; JSON keeps the contract's
	// "authenticated omitted" shape.
	SessionBusy bool `json:"-"`
}

// Status returns index statistics. Its Telegram part (auth, the upload limit)
// never waits for another process's Session lock: status reports the index,
// and a busy session only leaves auth unknown.
func (a *App) Status(ctx context.Context) (*StatusResult, error) {
	tgCtx := sessionlock.WithoutWait(ctx)
	channels, err := a.boundChannels(ctx)
	if err != nil {
		return nil, err
	}
	ch, err := a.channel(ctx)
	if err != nil {
		// Before init there is nothing to count, but auth and paths are
		// still worth reporting; an explicit selector that matches nothing
		// stays an error.
		if ae, ok := apperr.As(err); ok && ae.Code == apperr.ErrChannelNotFound && a.channelSelector(ctx) == "" && a.localRootSelector(ctx) == "" {
			out := &StatusResult{
				Initialized: false,
				Channels:    channels,
				DBPath:      a.Cfg.Storage.DBPath,
			}
			a.statusAuth(tgCtx, out)
			return out, nil
		}
		return nil, err
	}
	ctx = ch.telegramContext(ctx)
	channelID, tgID := ch.rowID, ch.tgIDStr
	counts := map[string]int{}
	rows, err := a.DB.Raw().QueryContext(ctx, `select status, count(*) from files where channel_id=? group by status`, channelID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var status string
		var n int
		_ = rows.Scan(&status, &n)
		counts[status] = n
	}
	out := &StatusResult{
		Initialized: true,
		ChannelID:   tgID,
		Channels:    channels,
		Files:       counts,
		DBPath:      a.Cfg.Storage.DBPath,
	}
	for _, bound := range channels {
		if bound.ChannelID == tgID && bound.TopicID == ch.topicID {
			out.Channel = &bound
		}
	}
	a.statusAuth(tgCtx, out)
	var lastScan, lastFull string
	var lastMsgID int
	_ = a.DB.Raw().QueryRowContext(ctx, `
		select coalesce(last_scanned_message_id,0), coalesce(last_full_scan_at,''), coalesce(updated_at,'')
		from scan_state where channel_id=?`, channelID).Scan(&lastMsgID, &lastFull, &lastScan)
	out.LastScannedMessageID = &lastMsgID
	out.LastFullScanAt = &lastFull
	out.LastScanAt = &lastScan
	var scanErrors int
	_ = a.DB.Raw().QueryRowContext(ctx, `select count(*) from scan_errors where channel_id=? and status='pending'`, channelID).Scan(&scanErrors)
	out.ScanErrorsPending = &scanErrors
	nowT := time.Now().UTC()
	staleCutoff := nowT.Add(-time.Duration(a.Cfg.Locks.TTLSeconds) * time.Second).Format(time.RFC3339)
	var stalePending int
	_ = a.DB.Raw().QueryRowContext(ctx, `select count(*) from files where channel_id=? and status='pending' and updated_at < ?`, channelID, staleCutoff).Scan(&stalePending)
	out.StalePending = &stalePending
	// Persisted resumable-upload states: abandoned attempts are collectable
	// via td repair --pending.
	if uploadStates, err := a.DB.CountUploadStates(ctx); err == nil {
		out.UploadStates = &uploadStates
	}
	var staleLocks int
	_ = a.DB.Raw().QueryRowContext(ctx, `select count(*) from operation_locks where expires_at < ?`, nowT.Format(time.RFC3339)).Scan(&staleLocks)
	orphaned := counts["orphaned"]
	uploadLimit := a.uploadLimit(tgCtx)
	out.StaleLocks = &staleLocks
	out.Orphaned = &orphaned
	out.UploadLimitBytes = &uploadLimit
	return out, nil
}

// BoundChannel is one channel bound to a local root by td init.
type BoundChannel struct {
	ChannelID string `json:"channel_id"`
	Title     string `json:"title"`
	LocalRoot string `json:"local_root"`
	TopicID   int    `json:"topic_id,omitempty"`
}

func (a *App) boundChannels(ctx context.Context) ([]BoundChannel, error) {
	rows, err := a.DB.Raw().QueryContext(ctx, `select tg_channel_id, title, coalesce(root_local_path,''), topic_id from channels order by id`)
	if err != nil {
		return nil, apperr.Wrap(apperr.ErrDB, "list channels", err)
	}
	defer func() { _ = rows.Close() }()
	out := []BoundChannel{}
	for rows.Next() {
		var ch BoundChannel
		if err := rows.Scan(&ch.ChannelID, &ch.Title, &ch.LocalRoot, &ch.TopicID); err != nil {
			return nil, apperr.Wrap(apperr.ErrDB, "list channels", err)
		}
		out = append(out, ch)
	}
	return out, rows.Err()
}

func (a *App) statusAuth(ctx context.Context, out *StatusResult) {
	user, ok, err := a.TG.Status(ctx)
	if err != nil {
		if ae, isApp := apperr.As(err); isApp && ae.Code == apperr.ErrSessionLocked {
			out.SessionBusy = true
		}
		return
	}
	out.Authenticated = &ok
	if ok && user != nil {
		out.UserID = user.ID
		out.DisplayName = &user.DisplayName
	}
}
