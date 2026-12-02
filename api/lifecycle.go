package api

import (
	"context"
	"sync"

	"github.com/go-resty/resty/v2"
)

// RequestLifecycle binds a resty client's requests to a cancellable context
// so shutdown can abort in-flight requests and retry loops immediately.
type RequestLifecycle struct {
	mu     sync.Mutex
	ctx    context.Context
	cancel context.CancelFunc
	client *resty.Client
}

// Attach configures client to use a cancellable request context by default.
func (l *RequestLifecycle) Attach(client *resty.Client) {
	l.mu.Lock()
	l.client = client
	l.ctx, l.cancel = context.WithCancel(context.Background())
	l.mu.Unlock()

	client.OnBeforeRequest(func(_ *resty.Client, r *resty.Request) error {
		if r.Context() == context.Background() {
			l.mu.Lock()
			ctx := l.ctx
			l.mu.Unlock()
			if ctx != nil {
				r.SetContext(ctx)
			}
		}
		return nil
	})
}

// CancelRequests aborts all currently in-flight periodic requests.
func (l *RequestLifecycle) CancelRequests() {
	l.mu.Lock()
	cancel := l.cancel
	l.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// PrepareShutdown switches to a bounded single-shot context for the final
// shutdown flush. Call only after periodic tasks have stopped.
func (l *RequestLifecycle) PrepareShutdown(ctx context.Context) {
	l.mu.Lock()
	oldCancel := l.cancel
	l.ctx, l.cancel = context.WithCancel(ctx)
	client := l.client
	l.mu.Unlock()
	if oldCancel != nil {
		oldCancel()
	}
	if client != nil {
		client.SetRetryCount(0)
	}
}
