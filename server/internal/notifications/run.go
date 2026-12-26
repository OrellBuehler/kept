package notifications

import (
	"context"
	"log"
	"sync"
	"time"

	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/jobs"
)

// Gather collects what the triggers of a user's settings look at.
type Gather func(ctx context.Context, userID string, settings TriggerSettings) (Facts, error)

// RunNotifications makes one pass over every user: it evaluates their triggers,
// drops events already notified and sends the rest as one message. An event is
// only marked as sent once a channel accepted it, so a failing channel is
// retried on the next pass.
func RunNotifications(ctx context.Context, smtp *SMTPConfig, gather Gather) error {
	users, err := UsersWithTriggers(ctx)
	if err != nil {
		return err
	}
	for _, u := range users {
		if err := notify(ctx, u, smtp, gather); err != nil {
			log.Printf("notification run failed %s", errs.Describe(err))
		}
	}
	return nil
}

func notify(ctx context.Context, u UserTriggers, smtp *SMTPConfig, gather Gather) error {
	kinds, err := ListEnabledChannelKinds(ctx, u.UserID)
	if err != nil || len(kinds) == 0 {
		return err
	}
	done, err := SentKeys(ctx, u.UserID)
	if err != nil {
		return err
	}
	facts, err := gather(ctx, u.UserID, u.Settings)
	if err != nil {
		return err
	}
	var events []Event
	var keys []string
	for _, e := range EvaluateTriggers(u.Settings, facts) {
		if !done.Has(e.Key) {
			events, keys = append(events, e), append(keys, e.Key)
		}
	}
	message := Digest(events)
	if message == nil {
		return nil
	}
	delivered, err := Deliver(ctx, u.UserID, *message, smtp)
	if delivered > 0 {
		if err := MarkSent(ctx, u.UserID, keys); err != nil {
			return err
		}
	}
	return err
}

const (
	checkEvery = time.Hour
	firstCheck = 2 * time.Minute
)

var (
	mu   sync.Mutex
	stop func()
)

// SMTP is the administrator's mail server, or nil when the email channel is not offered.
func SMTP() *SMTPConfig {
	config, err := SMTPConfigFromEnv()
	if err != nil {
		// Register refuses to start with such settings.
		log.Print(err)
		return nil
	}
	return config
}

// Register checks the SMTP environment variables (invalid values are an error)
// and starts the hourly evaluation; the result stops it. Called once at startup.
func Register(gather Gather) (func(), error) {
	mu.Lock()
	defer mu.Unlock()
	if stop != nil {
		return stop, nil
	}
	if _, err := SMTPConfigFromEnv(); err != nil {
		return nil, err
	}
	ticker := jobs.Ticker{Name: "notifications", Every: checkEvery, FirstAfter: firstCheck,
		Run: func(ctx context.Context) error { return RunNotifications(ctx, SMTP(), gather) }}.Start()
	stop = func() {
		ticker()
		mu.Lock()
		defer mu.Unlock()
		stop = nil
	}
	return stop, nil
}
