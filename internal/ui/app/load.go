package app

import (
	"context"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

const loadTimeout = 60 * time.Second

// loaded is the result of one load. A screen drops it when current(key, seq) is false.
type loaded[T any] struct {
	key   string
	seq   uint64
	value T
	err   error
}

func (l loaded[T]) loadKey() (string, uint64) { return l.key, l.seq }

type loadResult interface{ loadKey() (string, uint64) }

// load starts fn in a command. A new request of key cancels the older one and makes its result stale.
func load[T any](a *Model, key string, fn func(ctx context.Context) (T, error)) tea.Cmd {
	a.cancelKey(key)
	seq := a.nextSeq(key)
	a.traceKey(key)
	if a.userAction {
		a.inflight[key] = seq
	}
	ctx, cancel := context.WithTimeout(context.Background(), loadTimeout)
	a.cancels[key] = cancel
	return func() tea.Msg {
		v, err := fn(ctx)
		return loaded[T]{key: key, seq: seq, value: v, err: err}
	}
}

func (a *Model) traceKey(key string) {
	if a.trace != nil {
		a.trace(key)
	}
}

// current reports whether seq is the newest request of key.
func (a *Model) current(key string, seq uint64) bool { return a.seqs[key] == seq }

// nextSeq returns a sequence number of key above seqFloor, so that no result of an older model is current.
func (a *Model) nextSeq(key string) uint64 {
	a.seqs[key] = max(a.seqs[key], a.seqFloor) + 1
	return a.seqs[key]
}

func (a *Model) cancelKey(key string) {
	if cancel, ok := a.cancels[key]; ok {
		cancel()
		delete(a.cancels, key)
	}
	delete(a.inflight, key)
}

func (a *Model) invalidate(key string) {
	a.cancelKey(key)
	a.nextSeq(key)
}

func (a *Model) forgetKeys(prefix string) {
	for key, cancel := range a.cancels {
		if strings.HasPrefix(key, prefix) {
			cancel()
			delete(a.cancels, key)
		}
	}
	for key := range a.seqs {
		if strings.HasPrefix(key, prefix) {
			delete(a.seqs, key)
		}
	}
	for key := range a.inflight {
		if strings.HasPrefix(key, prefix) {
			delete(a.inflight, key)
		}
	}
}

func (a *Model) finishLoad(r loadResult) {
	key, seq := r.loadKey()
	if a.inflight[key] == seq {
		delete(a.inflight, key)
	}
	if a.seqs[key] == seq {
		if cancel, ok := a.cancels[key]; ok {
			cancel()
			delete(a.cancels, key)
		}
	}
}
