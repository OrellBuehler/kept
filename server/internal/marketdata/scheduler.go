package marketdata

import (
	"context"
	"log"
	"math/rand/v2"
	"sync"
	"time"

	"github.com/OrellBuehler/kept/server/internal/clock"
	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/investments"
	"github.com/OrellBuehler/kept/server/internal/jobs"
)

const (
	RefreshInterval = 6 * time.Hour
	firstRunDelay   = 5 * time.Minute
	jitter          = time.Minute
)

// RunRefresh is one pass over every user who opted in, waiting up to jitter
// before each. Failed requests are stored on the user's settings; only counts
// and codes are logged here.
func RunRefresh(ctx context.Context, jitter time.Duration) error {
	users, err := investments.ListMarketDataUserIDs(ctx)
	if err != nil {
		return err
	}
	for _, userID := range users {
		if jitter > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(rand.N(jitter)):
			}
		}
		result, err := investments.RefreshPrices(ctx, userID, clock.Today(), 0)
		if err != nil {
			log.Printf("market data: refresh failed %s", errs.Describe(err))
		} else if len(result.Errors) > 0 {
			log.Printf("market data: refresh finished with failed requests %d", len(result.Errors))
		}
	}
	return nil
}

var (
	mu   sync.Mutex
	stop func()
)

// Register sets the quote provider and starts the periodic refresh. Nothing is
// fetched for users who have not opted in.
func Register() {
	mu.Lock()
	defer mu.Unlock()
	if stop != nil {
		return
	}
	investments.SetQuoteProvider(Yahoo{})
	stop = jobs.Ticker{Name: "market data refresh", Every: RefreshInterval, FirstAfter: firstRunDelay,
		Run: func(ctx context.Context) error { return RunRefresh(ctx, jitter) }}.Start()
}

// Unregister stops the refresh and removes the provider.
func Unregister() {
	mu.Lock()
	defer mu.Unlock()
	if stop == nil {
		return
	}
	stop()
	stop = nil
	investments.SetQuoteProvider(nil)
}
