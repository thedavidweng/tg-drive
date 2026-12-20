package transfer

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	apperr "github.com/thedavidweng/tg-drive/core/errors"
	"github.com/thedavidweng/tg-drive/internal/service"
)

// tracker records one running Transfer from the reports of the call it runs.
type tracker struct {
	m *Manager
	// ctx writes to the index; it outlives the Transfer's cancellation so
	// a cancelled Transfer still records how it ended.
	ctx context.Context
	mu  sync.Mutex
	t   Transfer
	// growItems counts each reported item into ItemsTotal.
	growItems  bool
	written    time.Time
	bytesDone  atomic.Int64
	bytesTotal atomic.Int64
	lastWrite  atomic.Int64
	// lost cancels the run once a write finds this Manager no longer owns
	// the Transfer, so a retry that took the row over is not written over.
	lost context.CancelFunc
}

// observe is next with this Transfer's recording in front, so the index
// already shows a change when next reports it.
func (tr *tracker) observe(next service.Observer) service.Observer {
	return service.Observer{
		OnStage: func(it service.Item, st service.Stage) {
			if s, ok := stageOf[st]; ok {
				tr.enter(s)
			}
			if next.OnStage != nil {
				next.OnStage(it, st)
			}
		},
		OnProgress: func(p service.Progress) {
			tr.progress(p)
			if next.OnProgress != nil {
				next.OnProgress(p)
			}
		},
		OnItem: func(r service.ItemResult) {
			tr.item(r)
			if next.OnItem != nil {
				next.OnItem(r)
			}
		},
	}
}

var stageOf = map[service.Stage]Stage{
	service.StageHashing:     StageHashing,
	service.StageUploading:   StageUploading,
	service.StageDownloading: StageDownloading,
	service.StagePublishing:  StagePublishing,
}

// enter moves the Transfer to stage s. A single-file Transfer only moves
// forward through the lifecycle. A multi-item one runs one upload or
// download per item or directory group, so it shows the stage of the work in
// progress: after a group publishes, the next group's hashing or uploading is
// entered again rather than the Transfer sitting at publishing while it
// still sends bytes.
func (tr *tracker) enter(s Stage) {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	if tr.t.Kind.tracksBytes() {
		if s.rank() <= tr.t.Stage.rank() {
			return
		}
	} else if s == tr.t.Stage || tr.t.Stage.Terminal() {
		return
	}
	tr.t.Stage = s
	tr.write(time.Now().UTC())
	tr.notify(tr.m.opts.Observer.OnStage)
}

// tracksBytes reports whether a Transfer of this kind records byte
// progress: single-file Transfers do; multi-item ones count items instead.
func (k Kind) tracksBytes() bool {
	return k == KindUpload || k == KindDownload
}

func (tr *tracker) progress(p service.Progress) {
	tracksBytes := tr.t.Kind.tracksBytes()
	changed := false
	if tracksBytes {
		changed = tr.bytesDone.Load() != p.Done || (p.Total > 0 && tr.bytesTotal.Load() != p.Total)
		if !changed && p.Part == nil {
			return
		}
		tr.bytesDone.Store(p.Done)
		if p.Total > 0 {
			tr.bytesTotal.Store(p.Total)
		}
		if p.Part == nil && time.Now().UnixNano()-tr.lastWrite.Load() < int64(progressInterval) {
			return
		}
	}
	tr.mu.Lock()
	defer tr.mu.Unlock()
	if tracksBytes {
		tr.t.BytesDone = tr.bytesDone.Load()
		tr.t.BytesTotal = tr.bytesTotal.Load()
		if changed {
			tr.throttledWriteLocked()
		}
	}
	if p.Part != nil && tr.m.opts.Observer.OnPart != nil {
		tr.m.opts.Observer.OnPart(tr.t, p)
	}
}

// item records one item's outcome. Done counts completed and skipped items,
// so done and failed together account for every item reported.
func (tr *tracker) item(r service.ItemResult) {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	if tr.growItems {
		tr.t.ItemsTotal++
	}
	if r.Status == service.ItemFailed {
		tr.t.ItemsFailed++
	} else {
		tr.t.ItemsDone++
	}
	tr.throttledWriteLocked()
}

// throttledWriteLocked saves the Transfer's progress at most once per
// progressInterval; stage changes and the ending write happen at once.
func (tr *tracker) throttledWriteLocked() {
	now := time.Now()
	if now.Sub(tr.written) < progressInterval {
		return
	}
	tr.write(now.UTC())
	tr.notify(tr.m.opts.Observer.OnProgress)
}

// landed records where a completed call wrote: dest, and size bytes when
// it sent any.
func (tr *tracker) landed(dest string, size int64, sent bool) {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	tr.t.Dest = dest
	if sent {
		tr.t.BytesDone, tr.t.BytesTotal = size, size
		tr.bytesDone.Store(size)
		tr.bytesTotal.Store(size)
	}
}

// finish ends the Transfer: completed when err is nil, cancelled when err
// is the cancellation of the Transfer's context, and failed with err's
// code and message otherwise. A cancellation is recorded once the caller
// has normalized the error with apperr.AfterCancel, so a failure that left
// durable state (an orphaned upload, a repair) keeps its code and still
// ends the Transfer failed.
func (tr *tracker) finish(err error) {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	now := time.Now().UTC()
	switch {
	case err == nil:
		tr.t.Stage = StageCompleted
		// A call can succeed with items failed (its own lenient mode
		// reports them in the result), so done is what did not fail.
		tr.t.ItemsDone = tr.t.ItemsTotal - tr.t.ItemsFailed
	case apperr.IsCancelled(err):
		tr.t.Stage = StageCancelled
	default:
		tr.t.Stage = StageFailed
		if ae, ok := apperr.As(err); ok {
			tr.t.ErrorCode, tr.t.ErrorMessage = ae.Code, ae.Message
		} else {
			tr.t.ErrorCode, tr.t.ErrorMessage = "ERR_UNKNOWN", err.Error()
		}
	}
	tr.t.FinishedAt = &now
	tr.write(now)
	tr.notify(tr.m.opts.Observer.OnStage)
}

// write saves the Transfer's state. A failed write is not the call's
// failure: the call goes on, and the next write catches the index up. A
// write that finds the row no longer owned by this Manager means a retry
// took it over after the lease expired, so the run is cancelled rather than
// writing over the newer owner's state.
func (tr *tracker) write(now time.Time) {
	if tr.t.Kind.tracksBytes() {
		tr.t.BytesDone = tr.bytesDone.Load()
		tr.t.BytesTotal = tr.bytesTotal.Load()
	}
	tr.t.UpdatedAt = now
	tr.written = now
	tr.lastWrite.Store(now.UnixNano())
	row := tr.t.row()
	row.OwnerToken = tr.m.owner
	if ok, err := tr.m.app.DB.UpdateTransferState(tr.ctx, row); err == nil && !ok {
		tr.lost()
	}
}

func (tr *tracker) notify(fn func(Transfer)) {
	if fn != nil {
		fn(tr.t)
	}
}
