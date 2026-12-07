//go:build gui

package gui

import (
	"context"
	"fmt"
	"sync"

	apperr "github.com/thedavidweng/tg-drive/core/errors"
)

// promptAnswer is what the frontend sends back for one prompt.
type promptAnswer struct {
	value string
	err   error
}

// promptBroker is the interactive prompt machinery Auth and Import share:
// Ask assigns an ID under the service's prefix, registers the answer
// channel, hands the ID to send (which emits the prompt to the frontend),
// and waits for the answer the frontend returns through Answer or Cancel.
type promptBroker struct {
	mu      sync.Mutex
	prompts map[string]chan promptAnswer
	seq     int
	closed  bool
}

func newPromptBroker() *promptBroker {
	return &promptBroker{prompts: map[string]chan promptAnswer{}}
}

// Ask emits one prompt and waits for its answer. send receives the assigned
// ID (prefix plus a per-broker sequence number) and returns an error when
// the prompt cannot reach the frontend, in which case nothing waits.
func (b *promptBroker) Ask(ctx context.Context, prefix string, send func(id string) error) (string, error) {
	b.mu.Lock()
	if b.closed || ctx.Err() != nil {
		b.mu.Unlock()
		return "", apperr.Cancelled()
	}
	b.seq++
	id := fmt.Sprintf("%s%d", prefix, b.seq)
	ch := make(chan promptAnswer, 1)
	b.prompts[id] = ch
	b.mu.Unlock()
	defer func() {
		b.mu.Lock()
		delete(b.prompts, id)
		b.mu.Unlock()
	}()
	if err := send(id); err != nil {
		return "", err
	}
	select {
	case answer := <-ch:
		return answer.value, answer.err
	case <-ctx.Done():
		return "", apperr.Cancelled()
	}
}

// Answer supplies the value for the pending prompt with the given ID.
func (b *promptBroker) Answer(id, value string) error {
	return b.resolve(id, promptAnswer{value: value})
}

// Cancel aborts the pending prompt with the given ID, cancelling the call
// that asked.
func (b *promptBroker) Cancel(id string) error {
	return b.resolve(id, promptAnswer{err: apperr.Cancelled()})
}

func (b *promptBroker) resolve(id string, answer promptAnswer) error {
	b.mu.Lock()
	ch, ok := b.prompts[id]
	if b.closed {
		ok = false
	}
	b.mu.Unlock()
	if !ok {
		return apperr.New(apperr.ErrUsage, "no pending prompt with that id")
	}
	// The buffer holds one answer; a duplicate drops instead of parking this
	// binding call on a channel nobody reads any more.
	select {
	case ch <- answer:
	default:
	}
	return nil
}

// Close refuses later asks and answers; asks already waiting end through
// their own contexts.
func (b *promptBroker) Close() {
	b.mu.Lock()
	b.closed = true
	b.mu.Unlock()
}
