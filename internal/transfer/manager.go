package transfer

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"sync/atomic"
	"time"

	"github.com/thedavidweng/tg-drive/internal/service"
)

// defaultConcurrency applies when transfers.concurrency is unset.
const defaultConcurrency = 2

// progressInterval is the least time between two byte-progress writes of one
// Transfer. Stage changes are written at once.
const progressInterval = 250 * time.Millisecond

// Observer watches the Transfers of one Manager. Callbacks run on the
// goroutine that changed the Transfer, one at a time per Transfer and in the
// order its changes happen; they must return promptly. Every callback is
// optional.
type Observer struct {
	// OnStage reports a Transfer entering a stage, queued included.
	OnStage func(Transfer)
	// OnProgress reports a Transfer's byte or item progress, at most as
	// often as it is written to the index.
	OnProgress func(Transfer)
	// OnPart reports every confirmed upload part of a Transfer, unthrottled,
	// with the Transfer as it stands once the part is counted. The Progress
	// is the part's file's own: for a multi-file Transfer its Done and Total
	// are that member's bytes, not the Transfer's.
	OnPart func(Transfer, service.Progress)
}

// Options configures a Manager.
type Options struct {
	// FrontEnd is recorded as the creator of every Transfer submitted.
	FrontEnd FrontEnd
	// Observer receives every change to the Transfers this Manager runs.
	Observer Observer
	// Limiter is the run-slot budget, shared with every Manager given the
	// same one. Nil gives the Manager its own of transfers.concurrency
	// slots.
	Limiter *Limiter
}

// Manager submits Transfers and runs them on one App, at most
// transfers.concurrency at a time; the rest wait queued. A Manager owns the
// Transfers it submits. Reading Transfers (List, Get) needs no Telegram
// client, so an offline App serves them.
type Manager struct {
	app   *service.App
	opts  Options
	owner string
	slots *Limiter
	// running counts the Transfers this Manager submitted and has not
	// finished, queued ones included.
	running atomic.Int64
}

// Running is how many Transfers this Manager owns and has not finished.
// Another front end's Transfers keep running when this process ends, so they
// do not count.
func (m *Manager) Running() int { return int(m.running.Load()) }

// New returns a Manager running Transfers on app.
func New(app *service.App, opts Options) *Manager {
	slots := opts.Limiter
	if slots == nil {
		slots = NewLimiter(app.Cfg.Transfers.Concurrency)
	}
	m := &Manager{app: app, opts: opts, owner: newOwnerToken(), slots: slots}
	// Retention housekeeping at Manager start. A failed prune is not the
	// caller's failure: the next Manager start retries.
	_ = m.pruneFinished(context.Background(), time.Now().UTC().Add(-retention))
	return m
}

// pinChannel resolves the bound drive channel's Telegram ID for the
// Transfer record and pins it as the call's channel, so record and call
// agree. A channel that does not resolve is recorded empty and left to the
// use case to report, so its errors keep their precedence (a missing source
// over an unbound drive) and the command's output stays the same.
func (m *Manager) pinChannel(ctx context.Context) (context.Context, string) {
	channel, _ := m.app.ChannelTelegramID(ctx)
	root, _, _ := m.app.ForumBinding(ctx)
	ctx = service.WithChannel(ctx, channel)
	if root != "" {
		ctx = service.WithLocalRoot(ctx, root)
	}
	return ctx, channel
}

func newOwnerToken() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
