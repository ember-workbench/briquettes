package worker

import (
	"context"
	"sync"
)

// activityLifecycle owns every invocation admitted by this process. SDK Stop
// stops polling but does not join canceled activity cleanup; this owner does.
type activityLifecycle struct {
	mu         sync.Mutex
	ctx        context.Context
	cancel     context.CancelFunc
	stopping   bool
	active     sync.WaitGroup
	initialize func(context.Context) error
}

func newActivityLifecycle() *activityLifecycle {
	ctx, cancel := context.WithCancel(context.Background())
	return &activityLifecycle{ctx: ctx, cancel: cancel}
}

func (l *activityLifecycle) begin(ctx context.Context) (context.Context, func(), error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.stopping {
		return nil, nil, context.Canceled
	}
	l.active.Add(1)
	ctx, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(l.ctx, cancel)
	return ctx, func() {
		stop()
		cancel()
		l.active.Done()
	}, nil
}

func (l *activityLifecycle) stop() {
	l.mu.Lock()
	l.stopping = true
	l.cancel()
	l.mu.Unlock()
}
