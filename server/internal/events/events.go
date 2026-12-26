// Package events announces changes inside the process. The core emits, optional
// integrations subscribe at startup; a failing listener never affects the
// operation that emitted.
package events

import (
	"context"
	"sync"

	"github.com/OrellBuehler/kept/server/internal/bg"
)

type BillListener func(ctx context.Context, userID, billID string) error

var (
	mu    sync.Mutex
	next  int
	bills = map[int]BillListener{}
)

// OnBillChanged subscribes to bill changes; the result unsubscribes.
func OnBillChanged(fn BillListener) func() {
	mu.Lock()
	defer mu.Unlock()
	next++
	id := next
	bills[id] = fn
	return func() {
		mu.Lock()
		defer mu.Unlock()
		delete(bills, id)
	}
}

// BillChanged announces that a bill, its status or its allocations changed.
// Call it from db.AfterCommit. Listeners run detached.
func BillChanged(ctx context.Context, userID, billID string) {
	mu.Lock()
	list := make([]BillListener, 0, len(bills))
	for i := 1; i <= next; i++ {
		if fn, ok := bills[i]; ok {
			list = append(list, fn)
		}
	}
	mu.Unlock()
	for _, fn := range list {
		bg.Go(ctx, func(ctx context.Context) error { return fn(ctx, userID, billID) })
	}
}
