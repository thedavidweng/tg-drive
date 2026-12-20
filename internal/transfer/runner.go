package transfer

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"
	apperr "github.com/thedavidweng/tg-drive/core/errors"
)

// Handle is a Transfer submitted to this process's Manager.
type Handle[T any] struct {
	id     string
	done   chan struct{}
	result T
	err    error
}

// ID is the Transfer ID.
func (h *Handle[T]) ID() string { return h.id }

// Wait blocks until the Transfer ends, and returns the result and error of
// the call it ran. A cancelled Transfer ends promptly, after the call's
// cleanup.
func (h *Handle[T]) Wait() (T, error) {
	<-h.done
	return h.result, h.err
}

func submit[T any](ctx context.Context, m *Manager, t Transfer, options string,
	run func(ctx context.Context, tr *tracker) (T, error),
) (*Handle[T], error) {
	root, topic, err := m.app.ForumBinding(ctx)
	if err == nil && root != "" {
		var fields map[string]json.RawMessage
		if err := json.Unmarshal([]byte(options), &fields); err != nil {
			return nil, err
		}
		fields["logical_root"], err = json.Marshal(root)
		fields["topic_id"], _ = json.Marshal(topic)
		if err != nil {
			return nil, err
		}
		encoded, err := json.Marshal(fields)
		if err != nil {
			return nil, err
		}
		options = string(encoded)
	}
	now := time.Now().UTC()
	t.ID = uuid.NewString()
	t.Stage = StageQueued
	t.FrontEnd = m.opts.FrontEnd
	t.CreatedAt, t.UpdatedAt = now, now
	row := t.row()
	row.Options = options
	row.OwnerToken = m.owner
	// The owner leases the Transfer from submission on, renewed by the
	// heartbeat below: a queued Transfer whose process dies is interrupted
	// by its readers just like a running one.
	row.LeaseExpiresAt = formatTime(now.Add(m.app.LockTTL()))
	if err := m.app.DB.InsertTransfer(ctx, row); err != nil {
		return nil, err
	}
	return start(ctx, m, t, run), nil
}

// start runs an owned Transfer — freshly inserted or claimed by a retry —
// under the shared ctx contract: cancelling ctx cancels the Transfer,
// queued or running, which then ends cancelled, and Handle.Wait reports
// ERR_CANCELLED.
func start[T any](ctx context.Context, m *Manager, t Transfer,
	run func(ctx context.Context, tr *tracker) (T, error),
) *Handle[T] {
	tctx, cancel := context.WithCancel(ctx)
	// A Transfer submitted without an item total (the recursive kinds, whose
	// item count only the walk discovers) grows it as items report; one
	// submitted with a total keeps it.
	tr := &tracker{m: m, t: t, written: time.Now().UTC(), ctx: context.WithoutCancel(ctx), growItems: t.ItemsTotal == 0, lost: cancel}
	tr.bytesDone.Store(t.BytesDone)
	tr.bytesTotal.Store(t.BytesTotal)
	tr.lastWrite.Store(tr.written.UnixNano())
	stop := m.leaseHeartbeat(t.ID, tr.ctx, cancel)
	tr.notify(m.opts.Observer.OnStage)
	h := &Handle[T]{id: t.ID, done: make(chan struct{})}
	m.running.Add(1)
	go func() {
		// finish records the ending before the heartbeat stops and Wait
		// unblocks, so a finished Transfer's lease never advances again.
		defer close(h.done)
		defer m.running.Add(-1)
		defer stop()
		defer cancel()
		if err := m.slots.acquire(tctx); err != nil {
			h.err = apperr.Cancelled()
			tr.finish(h.err)
			return
		}
		defer m.slots.release()
		h.result, h.err = run(tctx, tr)
		// A Transfer ends cancelled, not failed, when its context stopped
		// it; AfterCancel keeps the code of a failure that left durable
		// state, which still ends the Transfer failed.
		if h.err != nil && tctx.Err() != nil {
			h.err = apperr.AfterCancel(h.err)
		}
		tr.finish(h.err)
	}()
	return h
}

func anyRun[T any](run func(context.Context, *tracker) (T, error)) func(context.Context, *tracker) (any, error) {
	return func(ctx context.Context, tr *tracker) (any, error) {
		return run(ctx, tr)
	}
}

// cancelPollInterval is how often an owner checks that it still holds its
// Transfer and whether another process asked to cancel it. It is far shorter
// than the lease heartbeat (a third of locks.ttl_seconds, five minutes by
// default), so a cancel from the GUI or td transfers lands within about a
// second.
const cancelPollInterval = time.Second

// leaseHeartbeat renews the Transfer's lease on the Operation-lock heartbeat
// (same TTL, renewed at one third of it) and polls its ownership and
// cancel-requested flag every cancelPollInterval. A set flag — written by any
// process sharing the index — cancels the Transfer's context, as does finding
// the lease lost, so a Transfer never runs unowned. It writes with writeCtx,
// which outlives the Transfer's cancellation. The returned stop waits for the
// heartbeat to exit.
func (m *Manager) leaseHeartbeat(id string, writeCtx context.Context, cancel context.CancelFunc) (stop func()) {
	ttl := m.app.LockTTL()
	interval := ttl / 3
	if interval <= 0 {
		interval = time.Second
	}
	stopCh := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(min(interval, cancelPollInterval))
		defer ticker.Stop()
		renewed := time.Now()
		for {
			select {
			case <-stopCh:
				return
			case now := <-ticker.C:
				if now.Sub(renewed) >= interval {
					ok, err := m.app.DB.RenewTransferLease(writeCtx, id, m.owner, formatTime(now.UTC().Add(ttl)))
					if err != nil || !ok {
						cancel()
						return
					}
					renewed = now
				}
				owned, requested, err := m.app.DB.TransferOwnership(writeCtx, id, m.owner)
				if err != nil || !owned || requested {
					cancel()
					return
				}
			}
		}
	}()
	return func() { close(stopCh); <-done }
}
