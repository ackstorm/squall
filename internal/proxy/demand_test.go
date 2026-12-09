// SPDX-License-Identifier: MIT

package proxy

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ackstorm/squall/internal/clock"
)

type fakePatcher struct {
	mu    sync.Mutex
	calls []time.Time
	err   error
}

func (p *fakePatcher) PatchDemand(_ context.Context, _ string, at time.Time) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.err != nil {
		return p.err
	}
	p.calls = append(p.calls, at)
	return nil
}

func (p *fakePatcher) count() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.calls)
}

func TestDemandCoalescer_ConcurrentSignalsCollapseToOnePatch(t *testing.T) {
	fc := clock.NewFakeClock(time.Now())
	p := &fakePatcher{}
	c := NewDemandCoalescer(p, time.Minute, fc)

	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c.Signal(context.Background(), "qwen")
		}()
	}
	wg.Wait()

	if got := p.count(); got != 1 {
		t.Fatalf("Patcher calls = %d, want exactly 1 for 20 concurrent Signals inside one cooldown", got)
	}
}

func TestDemandCoalescer_RefreshesAfterCooldownElapses(t *testing.T) {
	fc := clock.NewFakeClock(time.Now())
	p := &fakePatcher{}
	c := NewDemandCoalescer(p, time.Minute, fc)

	c.Signal(context.Background(), "qwen")
	c.Signal(context.Background(), "qwen") // still inside cooldown -> suppressed.
	if got := p.count(); got != 1 {
		t.Fatalf("after 2 Signals inside cooldown: calls = %d, want 1", got)
	}

	fc.Advance(time.Minute + time.Second) // demand persists, self-expiring annotation must be refreshed.
	c.Signal(context.Background(), "qwen")
	if got := p.count(); got != 2 {
		t.Fatalf("after cooldown elapsed: calls = %d, want 2 (a refresh, not a one-shot write)", got)
	}
}

func TestDemandCoalescer_PerModelIndependence(t *testing.T) {
	fc := clock.NewFakeClock(time.Now())
	p := &fakePatcher{}
	c := NewDemandCoalescer(p, time.Minute, fc)

	c.Signal(context.Background(), "qwen")
	c.Signal(context.Background(), "llama")
	if got := p.count(); got != 2 {
		t.Fatalf("calls = %d, want 2 (independent per-model cooldowns)", got)
	}
}

func TestDemandCoalescer_FailedPatchDoesNotSuppressNextSignal(t *testing.T) {
	fc := clock.NewFakeClock(time.Now())
	p := &fakePatcher{err: errors.New("patch failed")}
	c := NewDemandCoalescer(p, time.Minute, fc)

	c.Signal(context.Background(), "qwen")
	if got := p.count(); got != 0 {
		t.Fatalf("calls with a failing Patcher = %d, want 0 (nothing recorded, but no panic)", got)
	}

	p.mu.Lock()
	p.err = nil
	p.mu.Unlock()

	// A failed attempt must not have set lastSuccess, so the very next
	// Signal (still inside what would have been the cooldown window) must
	// retry rather than being suppressed for a full cooldown by the
	// transient failure.
	c.Signal(context.Background(), "qwen")
	if got := p.count(); got != 1 {
		t.Fatalf("calls after retry following a failure = %d, want 1", got)
	}
}

// blockingPatcher holds every call until release is closed or its context ends.
type blockingPatcher struct {
	entered chan struct{}
	release chan struct{}
	calls   int32
}

func (p *blockingPatcher) PatchDemand(ctx context.Context, _ string, _ time.Time) error {
	atomic.AddInt32(&p.calls, 1)
	p.entered <- struct{}{}
	select {
	case <-p.release:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// D199 (4): a Signal that finds a patch in flight must not wait behind it.
func TestDemandCoalescer_SignalDoesNotWaitBehindAPatchInFlight(t *testing.T) {
	p := &blockingPatcher{entered: make(chan struct{}, 2), release: make(chan struct{})}
	c := NewDemandCoalescer(p, time.Minute, clock.NewFakeClock(time.Now()))
	go c.Signal(context.Background(), "qwen")
	<-p.entered

	done := make(chan struct{})
	go func() { c.Signal(context.Background(), "qwen"); close(done) }()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("second Signal waited behind the in-flight patch")
	}
	close(p.release)
	if got := atomic.LoadInt32(&p.calls); got != 1 {
		t.Fatalf("Patcher calls = %d, want 1", got)
	}
}

// D199 (4): a patch the API server never answers is cut off, so the lock frees.
func TestDemandCoalescer_PatchTimesOut(t *testing.T) {
	p := &blockingPatcher{entered: make(chan struct{}, 2), release: make(chan struct{})}
	c := NewDemandCoalescer(p, time.Minute, clock.NewFakeClock(time.Now()))
	c.patchTimeout = 50 * time.Millisecond

	done := make(chan struct{})
	go func() { c.Signal(context.Background(), "qwen"); close(done) }()
	<-p.entered
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Signal still blocked 5s after a 50ms patch timeout")
	}
	go c.Signal(context.Background(), "qwen") // the failed patch armed no cooldown: this one retries
	select {
	case <-p.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("no retry after the timed-out patch")
	}
	close(p.release)
}
