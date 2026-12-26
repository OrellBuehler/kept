// Package bg tracks fire-and-forget work, so shutdown and tests can wait for it.
package bg

import (
	"context"
	"log"
	"sync"
	"time"

	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/errs"
)

var (
	mu       sync.Mutex
	inFlight int
	idle     = sync.NewCond(&mu)
)

// Go runs fn detached from the caller: outside its transaction and not
// cancelled with it, but with its values (the actor). An error is logged by code only.
func Go(ctx context.Context, fn func(ctx context.Context) error) {
	ctx = db.Outside(context.WithoutCancel(ctx))
	mu.Lock()
	inFlight++
	mu.Unlock()
	go func() {
		defer func() {
			if r := recover(); r != nil {
				log.Printf("detached task panicked: %T", r)
			}
			mu.Lock()
			inFlight--
			if inFlight == 0 {
				idle.Broadcast()
			}
			mu.Unlock()
		}()
		if err := fn(ctx); err != nil {
			log.Printf("detached task failed: %s", errs.Describe(err))
		}
	}()
}

// Drain waits until no detached work is left; false when that takes too long.
func Drain(timeout time.Duration) bool {
	expired := false
	timer := time.AfterFunc(timeout, func() {
		mu.Lock()
		expired = true
		idle.Broadcast()
		mu.Unlock()
	})
	defer timer.Stop()
	mu.Lock()
	defer mu.Unlock()
	for inFlight > 0 && !expired {
		idle.Wait()
	}
	return inFlight == 0
}
