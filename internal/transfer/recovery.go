package transfer

import (
	"context"
	"encoding/json"
	"os"
	"time"

	"github.com/thedavidweng/tg-drive/adapters/native/sqlitestore"
	apperr "github.com/thedavidweng/tg-drive/core/errors"
	"github.com/thedavidweng/tg-drive/internal/service"
)

// Cancel requests the cancellation of a non-terminal Transfer, from any
// process sharing the index: the owner notices the flag on its lease
// heartbeat and ends the Transfer cancelled. Cancelling while the request
// is already recorded is a no-op; an ended Transfer is ERR_USAGE and an
// unknown ID is ERR_TRANSFER_NOT_FOUND.
func (m *Manager) Cancel(ctx context.Context, id string) (*Transfer, error) {
	set, err := m.app.DB.SetTransferCancelRequested(ctx, id)
	if err != nil {
		return nil, err
	}
	t, err := m.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if !set {
		return nil, apperr.New(apperr.ErrUsage, "transfer already ended ("+string(t.Stage)+"): "+id)
	}
	return t, nil
}

// Filter selects Transfers to list. The zero Filter selects the active
// (not yet ended) Transfers.
type Filter struct {
	// All selects every Transfer, ended ones included.
	All bool
	// Stage, when set, selects only the Transfers in that stage.
	Stage Stage
}

// List returns the Transfers f selects, newest first.
func (m *Manager) List(ctx context.Context, f Filter) ([]Transfer, error) {
	// Interrupted Transfers are found by reading, and a stage filter reads
	// rows already in that stage: the marking pass runs over everything
	// still active before the filtered query.
	if err := m.interruptExpired(ctx); err != nil {
		return nil, err
	}
	var stages []string
	switch {
	case f.Stage != "":
		stages = []string{string(f.Stage)}
	case !f.All:
		stages = activeStages()
	}
	rows, err := m.app.DB.ListTransfers(ctx, stages)
	if err != nil {
		return nil, err
	}
	out := make([]Transfer, len(rows))
	for i, r := range rows {
		out[i] = fromRow(r)
	}
	return out, nil
}

// Get returns the Transfer with id, failing with ERR_TRANSFER_NOT_FOUND when
// there is none.
func (m *Manager) Get(ctx context.Context, id string) (*Transfer, error) {
	r, err := m.getRow(ctx, id)
	if err != nil {
		return nil, err
	}
	t := fromRow(*r)
	return &t, nil
}

// getRow reads one Transfer's row, marking it interrupted first when its
// owner's lease expired.
func (m *Manager) getRow(ctx context.Context, id string) (*sqlitestore.TransferRow, error) {
	r, err := m.app.DB.GetTransfer(ctx, id)
	if err != nil {
		return nil, err
	}
	if r == nil {
		return nil, apperr.New(apperr.ErrTransferNotFound, "no transfer with id "+id)
	}
	if err := m.interruptRow(ctx, r, formatTime(time.Now().UTC())); err != nil {
		return nil, err
	}
	return r, nil
}

// Retry re-runs a failed, cancelled, or interrupted Transfer from its
// recorded request, under the same ctx contract as SubmitUpload. The
// Transfer keeps its ID and creation time; this process's Manager becomes
// its new owner. A completed Transfer is already done and a running one
// still has its owner — its fresh lease is what keeps it active — so both
// are ERR_USAGE, as is a Transfer a concurrent retry claimed first. An
// interrupted upload resumes from the parts upload_progress saved; a
// download starts over, having no saved parts. obs observes the re-run
// call, like the Observer field of the Submit requests.
func (m *Manager) Retry(ctx context.Context, id string, obs service.Observer) (*Handle[any], error) {
	r, err := m.getRow(ctx, id)
	if err != nil {
		return nil, err
	}
	t := fromRow(*r)
	switch t.Stage {
	case StageFailed, StageCancelled, StageInterrupted:
	case StageCompleted:
		return nil, apperr.New(apperr.ErrUsage, "transfer already completed: "+id)
	default:
		return nil, apperr.New(apperr.ErrUsage,
			"transfer is still "+string(t.Stage)+" (only failed, cancelled, or interrupted transfers can be retried): "+id)
	}
	run, err := m.retryRun(&t, r.Options, obs)
	if err != nil {
		return nil, err
	}
	// Re-select the recorded peer/topic before claiming a retry. A root that
	// was rebound must not redirect durable work to a different topic.
	var route struct {
		LogicalRoot string `json:"logical_root"`
		TopicID     int    `json:"topic_id"`
	}
	if err := json.Unmarshal([]byte(r.Options), &route); err != nil {
		return nil, err
	}
	if t.Channel != "" {
		ctx = service.WithChannel(ctx, t.Channel)
	}
	if route.LogicalRoot != "" {
		ctx = service.WithLocalRoot(ctx, route.LogicalRoot)
		_, topic, err := m.app.ForumBinding(ctx)
		if err != nil {
			return nil, err
		}
		peer, err := m.app.ChannelTelegramID(ctx)
		if err != nil {
			return nil, err
		}
		if topic != route.TopicID || peer != t.Channel {
			return nil, apperr.New(apperr.ErrUsage, "transfer logical root was rebound to a different peer/topic")
		}
	}
	now := time.Now().UTC()
	t.Stage = StageQueued
	t.FinishedAt = nil
	t.ErrorCode, t.ErrorMessage = "", ""
	t.CancelRequested = false
	t.BytesDone, t.ItemsDone, t.ItemsFailed = 0, 0, 0
	t.UpdatedAt = now
	claim := t.row()
	claim.OwnerToken = m.owner
	claim.LeaseExpiresAt = formatTime(now.Add(m.app.LockTTL()))
	claimed, err := m.app.DB.ClaimTransfer(ctx, claim)
	if err != nil {
		return nil, err
	}
	if !claimed {
		return nil, apperr.New(apperr.ErrUsage, "transfer was claimed by another retry: "+id)
	}

	return start(ctx, m, t, run), nil
}

// retryRun rebuilds a Transfer's recorded request as the call to re-run,
// resetting t's progress totals for the new run the way the Submit of its
// kind sets them.
func (m *Manager) retryRun(t *Transfer, options string, obs service.Observer) (func(ctx context.Context, tr *tracker) (any, error), error) {
	switch t.Kind {
	case KindUpload:
		o, err := parseOptions[uploadOptions](options)
		if err != nil {
			return nil, err
		}
		t.ItemsTotal = 1
		if st, err := os.Stat(t.Source); err == nil && st.Mode().IsRegular() {
			t.BytesTotal = st.Size()
		} else {
			t.BytesTotal = 0
		}
		callOpts := o.upload()
		callOpts.Observer = obs
		return anyRun(m.uploadRunner(t.Source, t.Dest, o.Policy, o.NoHash, o.presentation(), callOpts)), nil
	case KindAlbumUpload:
		o, err := parseOptions[uploadOptions](options)
		if err != nil {
			return nil, err
		}
		t.BytesTotal, t.ItemsTotal = 0, len(o.Sources)
		callOpts := o.upload()
		callOpts.Observer = obs
		return anyRun(m.albumUploadRunner(o.Sources, t.Dest, o.Policy, o.NoHash, o.presentation(), callOpts)), nil
	case KindRecursiveUpload:
		o, err := parseOptions[uploadOptions](options)
		if err != nil {
			return nil, err
		}
		t.BytesTotal, t.ItemsTotal = 0, 0
		callOpts := o.upload()
		callOpts.Observer = obs
		return anyRun(m.recursiveUploadRunner(t.Source, t.Dest, o.Policy, o.ContinueOnError, o.NoHash, o.IncludeEmptyDirs, o.presentation(), callOpts)), nil
	case KindDownload:
		o, err := parseOptions[downloadOptions](options)
		if err != nil {
			return nil, err
		}
		t.BytesTotal, t.ItemsTotal = 0, 1
		// Resume: what the earlier run already landed is done, not a
		// conflict with the recorded policy.
		callOpts := service.DownloadOptions{Resume: true, Observer: obs}
		return anyRun(m.downloadRunner(t.Source, t.Dest, o.Policy, callOpts)), nil
	case KindRecursiveDownload:
		o, err := parseOptions[downloadOptions](options)
		if err != nil {
			return nil, err
		}
		t.BytesTotal, t.ItemsTotal = 0, 0
		callOpts := service.DownloadOptions{Resume: true, Observer: obs}
		return anyRun(m.recursiveDownloadRunner(t.Source, t.Dest, o.Policy, o.ContinueOnError, callOpts)), nil
	default:
		return nil, apperr.New(apperr.ErrUsage, "retry is not implemented for transfer kind "+string(t.Kind))
	}
}

var activeStageNames = activeStagesUncached()

func activeStagesUncached() []string {
	var stages []string
	for _, s := range lifecycle {
		if !s.Terminal() {
			stages = append(stages, string(s))
		}
	}
	return stages
}

// activeStages is the stage filter for Transfers that have not ended.
func activeStages() []string {
	return activeStageNames
}

// interruptExpired marks every active Transfer whose owner vanished — its
// lease expired without a renewal — interrupted. The reader claims nothing:
// it leaves the owner token in place for a retry to take over. An empty
// lease on an active Transfer counts as expired: an owner leases its
// Transfer from submission.
func (m *Manager) interruptExpired(ctx context.Context) error {
	rows, err := m.app.DB.ListTransfers(ctx, activeStages())
	if err != nil {
		return err
	}
	nowStr := formatTime(time.Now().UTC())
	for i := range rows {
		if err := m.interruptRow(ctx, &rows[i], nowStr); err != nil {
			return err
		}
	}
	return nil
}

// interruptRow marks one read row interrupted when its lease expired,
// updating it in place. The compare-and-swap on the lease value turns the
// marking into a no-op when the owner's renewal landed since the read.
func (m *Manager) interruptRow(ctx context.Context, r *sqlitestore.TransferRow, nowStr string) error {
	if r.FinishedAt != "" || r.LeaseExpiresAt > nowStr {
		return nil
	}
	marked, err := m.app.DB.InterruptTransfer(ctx, r.ID, r.LeaseExpiresAt, nowStr)
	if err != nil {
		return err
	}
	if marked {
		r.Stage = string(StageInterrupted)
		r.UpdatedAt, r.FinishedAt = nowStr, nowStr
	}
	return nil
}
