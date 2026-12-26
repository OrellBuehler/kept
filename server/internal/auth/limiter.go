package auth

import (
	"container/list"
	"math"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/OrellBuehler/kept/server/internal/clock"
	"github.com/OrellBuehler/kept/server/internal/errs"
)

const (
	WindowMs             = 15 * 60 * 1000
	MaxFailuresPerUserIP = 5
	MaxFailuresPerIP     = 20
	// Failures on one username across all addresses before attempts on it are
	// slowed down (never blocked).
	delayAfterPerUser = 10
	delayStepMs       = 250
	delayMaxMs        = 5000
	maxQueuedPerUser  = 3
	maxQueuedGlobal   = 200
	maxTrackedKeys    = 10_000
	// How long a successful login keeps its address "known" for that username.
	successTTLMs        = 30 * 24 * 60 * 60 * 1000
	maxTrackedSuccesses = 10_000
	sweepThreshold      = 5000
	Unlimited           = math.MaxInt
	// Unknown calendar link tokens per client address before that address is told to back off.
	CalendarFailuresPerIP = 20
)

const RateLimitedCode = "rate_limited"

// RateLimited is the error of a blocked attempt; Reason holds the minutes.
func RateLimited(minutes int64) *errs.Error {
	unit := "minutes"
	if minutes == 1 {
		unit = "minute"
	}
	e := errs.Newf(RateLimitedCode, "Too many attempts, try again in %d %s.", minutes, unit)
	e.Name = "RateLimitedError"
	e.Reason = strconv.FormatInt(minutes, 10)
	return e
}

// RetryAfterMinutes is how long a RateLimitedError asks to wait; false for other errors.
func RetryAfterMinutes(err error) (int64, bool) {
	e := errs.As(err)
	if e == nil || e.Code != RateLimitedCode {
		return 0, false
	}
	n, parseErr := strconv.ParseInt(e.Reason, 10, 64)
	return n, parseErr == nil
}

// ordered is a map that remembers insertion order, for evicting the stalest entry.
type ordered[V any] struct {
	items map[string]*list.Element
	order *list.List
}
type pair[V any] struct {
	key   string
	value V
}

func newOrdered[V any]() *ordered[V] {
	return &ordered[V]{map[string]*list.Element{}, list.New()}
}
func (o *ordered[V]) get(k string) (V, bool) {
	if e, ok := o.items[k]; ok {
		return e.Value.(*pair[V]).value, true
	}
	var zero V
	return zero, false
}
func (o *ordered[V]) delete(k string) {
	if e, ok := o.items[k]; ok {
		o.order.Remove(e)
		delete(o.items, k)
	}
}
func (o *ordered[V]) replace(k string, v V) {
	if e, ok := o.items[k]; ok {
		e.Value.(*pair[V]).value = v
		return
	}
	o.items[k] = o.order.PushBack(&pair[V]{k, v})
}
func (o *ordered[V]) push(k string, v V) { o.delete(k); o.replace(k, v) }
func (o *ordered[V]) trim(limit int) {
	for len(o.items) > limit {
		o.delete(o.order.Front().Value.(*pair[V]).key)
	}
}

type lane struct {
	waiting int
	tail    chan struct{}
}

// Limiter is a sliding-window failure limiter. An attempt is reserved before
// it is verified and refunded only on success, so parallel guesses cannot slip
// past the check. It blocks per username+address and per address; a username
// alone is never blocked (anyone could lock a known account out), but many
// failures on one username across all addresses queue further attempts on it,
// one at a time, each after a growing delay, in a bounded queue.
type Limiter struct {
	mu         sync.Mutex
	windowMs   int64
	perUserIP  int
	perIP      int
	delayAfter int
	failures   *ordered[[]int64]
	successes  *ordered[int64]
	lanes      map[string]*lane
	queued     int
	Sleep      func(time.Duration)
}

func NewLimiter(windowMs int64, perUserIP, perIP, delayAfter int) *Limiter {
	return &Limiter{windowMs: windowMs, perUserIP: perUserIP, perIP: perIP, delayAfter: delayAfter,
		failures: newOrdered[[]int64](), successes: newOrdered[int64](), lanes: map[string]*lane{}, Sleep: time.Sleep}
}

func (l *Limiter) recent(key string, now int64) []int64 {
	all, ok := l.failures.get(key)
	if !ok {
		return nil
	}
	cutoff := now - l.windowMs
	kept := make([]int64, 0, len(all)+1)
	for _, t := range all {
		if t > cutoff {
			kept = append(kept, t)
		}
	}
	if len(kept) == 0 {
		l.failures.delete(key)
	} else if len(kept) != len(all) {
		l.failures.replace(key, kept)
	}
	return kept
}

func (l *Limiter) blockedFor(key string, limit int, now int64) int64 {
	recent := l.recent(key, now)
	if len(recent) < limit {
		return 0
	}
	return recent[len(recent)-limit] + l.windowMs - now
}

// RecordSuccess remembers that this address completed a full login as this
// user; such a client skips the per-username queue. In memory only.
func (l *Limiter) RecordSuccess(username, ip string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.successes.push(ip+"|"+username, int64(clock.Now()))
	l.successes.trim(maxTrackedSuccesses)
}

func (l *Limiter) known(username, ip string, now int64) bool {
	key := ip + "|" + username
	at, ok := l.successes.get(key)
	if ok && now-at > successTTLMs {
		l.successes.delete(key)
		return false
	}
	return ok
}

// Attempt is a reserved or refused attempt.
type Attempt struct {
	Allowed           bool
	RetryAfterMs      int64
	RetryAfterMinutes int64
	DelayMs           int64
	limiter           *Limiter
	username, ip      string
	at                int64
	prev, mine        chan struct{}
	left              bool
}

// Acquire checks the limits and, if allowed, reserves one attempt.
func (l *Limiter) Acquire(username, ip string) *Attempt { return l.acquire(username, ip, false) }

func (l *Limiter) acquire(username, ip string, throttle bool) *Attempt {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := int64(clock.Now())
	userIP, addr, user := "u|"+ip+"|"+username, "ip|"+ip, "n|"+username
	if wait := max(l.blockedFor(userIP, l.perUserIP, now), l.blockedFor(addr, l.perIP, now)); wait > 0 {
		return &Attempt{RetryAfterMs: wait, RetryAfterMinutes: max(1, (wait+59_999)/60_000)}
	}
	a := &Attempt{Allowed: true, limiter: l, username: username, ip: ip, at: now}
	if l.delayAfter != Unlimited {
		if over := len(l.recent(user, now)) - l.delayAfter + 1; over > 0 && !l.known(username, ip, now) {
			a.DelayMs = min(delayMaxMs, int64(over)*delayStepMs)
		}
	}
	ln := l.lanes[username]
	queue := throttle && a.DelayMs > 0
	if queue && (ln != nil && ln.waiting >= maxQueuedPerUser || l.queued >= maxQueuedGlobal) {
		return &Attempt{RetryAfterMs: delayMaxMs, RetryAfterMinutes: 1}
	}
	if len(l.failures.items) > sweepThreshold {
		for k := range l.failures.items {
			l.recent(k, now)
		}
	}
	for _, k := range []string{userIP, addr, user} {
		l.failures.push(k, append(l.recent(k, now), now))
	}
	l.failures.trim(maxTrackedKeys)
	if queue {
		if ln == nil {
			ln = &lane{}
			l.lanes[username] = ln
		}
		a.prev, a.mine = ln.tail, make(chan struct{})
		ln.tail = a.mine
		ln.waiting++
		l.queued++
	}
	return a
}

// Err is the error of a refused attempt, nil when it is allowed.
func (a *Attempt) Err() error {
	if a.Allowed {
		return nil
	}
	return RateLimited(a.RetryAfterMinutes)
}

// Reserve is Acquire for attempts that wait out the delay in the bounded
// queue: call WaitTurn, and Done in a defer.
func (l *Limiter) Reserve(username, ip string) (*Attempt, error) {
	a := l.acquire(username, ip, true)
	return a, a.Err()
}

// WaitTurn waits until earlier queued attempts are done and the delay has passed.
func (a *Attempt) WaitTurn() {
	if a.mine == nil {
		return
	}
	if a.prev != nil {
		<-a.prev
	}
	a.limiter.Sleep(time.Duration(a.DelayMs) * time.Millisecond)
}

// Done leaves the queue. It may be called twice.
func (a *Attempt) Done() {
	if a.mine == nil {
		return
	}
	l := a.limiter
	l.mu.Lock()
	defer l.mu.Unlock()
	if a.left {
		return
	}
	a.left = true
	close(a.mine)
	l.queued--
	if ln := l.lanes[a.username]; ln != nil {
		if ln.waiting--; ln.waiting <= 0 {
			delete(l.lanes, a.username)
		}
	}
}

// Release refunds a successful attempt and clears the username+address counter.
func (a *Attempt) Release() {
	l := a.limiter
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, k := range []string{"ip|" + a.ip, "n|" + a.username} {
		if all, ok := l.failures.get(k); ok {
			if i := slices.Index(all, a.at); i >= 0 {
				all = slices.Delete(slices.Clone(all), i, i+1)
			}
			if len(all) == 0 {
				l.failures.delete(k)
			} else {
				l.failures.replace(k, all)
			}
		}
	}
	l.failures.delete("u|" + a.ip + "|" + a.username)
}

// Reset forgets everything. Tests only.
func (l *Limiter) Reset() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.failures, l.successes, l.lanes, l.queued = newOrdered[[]int64](), newOrdered[int64](), map[string]*lane{}, 0
}

func perUser(limit int) *Limiter { return NewLimiter(WindowMs, limit, Unlimited, Unlimited) }

var (
	LoginLimiter = NewLimiter(WindowMs, MaxFailuresPerUserIP, MaxFailuresPerIP, delayAfterPerUser)
	// PasswordChangeLimiter counts current-password guesses, keyed by user id (ip "-").
	PasswordChangeLimiter = perUser(MaxFailuresPerUserIP)
	// SecondFactorLimiter counts second-step codes at login, keyed by user id and address.
	SecondFactorLimiter = NewLimiter(WindowMs, MaxFailuresPerUserIP, MaxFailuresPerIP, delayAfterPerUser)
	// TwoFactorManageLimiter: password and code for changes of the second factor, by user id (ip "-").
	TwoFactorManageLimiter = perUser(MaxFailuresPerUserIP)
	// PasskeyLoginLimiter: passwordless sign-ins per address (username "passkey").
	PasskeyLoginLimiter = perUser(MaxFailuresPerUserIP * 2)
	// PasskeyOptionsLimiter: passkey option requests per address; never refunded.
	PasskeyOptionsLimiter = perUser(60)
	// AppSignInLimiter: an app's browser sign-in per address, starts and token requests apart; never refunded.
	AppSignInLimiter = perUser(60)
	// SetupLimiter: first-run submissions per address (username "setup").
	SetupLimiter = perUser(MaxFailuresPerUserIP * 2)
	// AdminActionLimiter: password confirmation of administrator actions, by user id (ip "-").
	AdminActionLimiter = perUser(MaxFailuresPerUserIP)
	// APITokenConfirmLimiter: confirmation when creating an API token, by user id (ip "-").
	APITokenConfirmLimiter = perUser(MaxFailuresPerUserIP)
	// CalendarLinkLimiter counts refused calendar link tokens per address; a
	// request with a valid link gives its attempt back.
	CalendarLinkLimiter = NewLimiter(WindowMs, CalendarFailuresPerIP, CalendarFailuresPerIP, Unlimited)
)
