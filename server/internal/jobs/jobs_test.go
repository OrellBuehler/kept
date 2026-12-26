package jobs_test

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/OrellBuehler/kept/server/internal/audit"
	"github.com/OrellBuehler/kept/server/internal/bg"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/jobs"
	"github.com/OrellBuehler/kept/server/internal/parity"
)

var ctx = context.Background()

// The replay also opens the database the other tests use.
func TestParity(t *testing.T) {
	parity.Run(t, parity.Funcs{"scheduling.closeJobLocks": jobs.CloseLocks}, nil)
}

func run(t *testing.T, name string, fn func(context.Context) error) (bool, error) {
	t.Helper()
	if db.Current() == nil {
		t.Skip("needs the database TestParity opens")
	}
	return jobs.RunExclusive(ctx, name, fn)
}

func TestRunExclusive(t *testing.T) {
	calls := 0
	count := func(context.Context) error { calls++; return nil }
	if ran, err := run(t, "job-a", count); !ran || err != nil || calls != 1 {
		t.Fatal(ran, err, calls)
	}
	boom := errors.New("boom")
	if _, err := run(t, "job-a", func(context.Context) error { return boom }); !errors.Is(err, boom) {
		t.Fatal(err)
	}
	if ran, err := run(t, "job-a", count); !ran || err != nil {
		t.Fatal("still locked", ran, err)
	}
}

func TestLockIsExclusive(t *testing.T) {
	if !db.IsPostgres() {
		t.Skip("SQLite has one instance, so a job always runs")
	}
	held, release, done := make(chan struct{}), make(chan struct{}), make(chan bool)
	go func() {
		ran, _ := jobs.RunExclusive(ctx, "job-a", func(context.Context) error {
			close(held)
			<-release
			return nil
		})
		done <- ran
	}()
	<-held
	nothing := func(context.Context) error { return nil }
	if ran, err := run(t, "job-a", nothing); ran || err != nil {
		t.Error("ran beside the holder", ran, err)
	}
	if ran, err := run(t, "job-b", nothing); !ran || err != nil {
		t.Error("another job was held up", ran, err)
	}
	close(release)
	if !<-done {
		t.Error("the holder did not run")
	}
	if ran, _ := run(t, "job-a", nothing); !ran {
		t.Error("the lock was not released")
	}
	if err := jobs.CloseLocks(); err != nil {
		t.Fatal(err)
	}
	if ran, err := run(t, "job-a", nothing); !ran || err != nil {
		t.Error("no new pool after closing", ran, err)
	}
}

func wait(t *testing.T, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); !ok(); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("waited too long")
		}
	}
}

func TestTicker(t *testing.T) {
	if db.Current() == nil {
		t.Skip("needs the database TestParity opens")
	}
	var runs atomic.Int32
	stop := jobs.Ticker{Name: "t", Every: 10 * time.Millisecond, FirstAfter: time.Millisecond, Run: func(ctx context.Context) error {
		if a := audit.Current(ctx); a == nil || a.Kind != audit.System || *a.Label != "t" {
			t.Error("not the system's work", a)
		}
		// A failing run does not stop the next.
		if runs.Add(1) == 1 {
			return errors.New("boom")
		}
		return nil
	}}.Start()
	wait(t, func() bool { return runs.Load() > 2 })
	stop()
	stop()
	time.Sleep(20 * time.Millisecond)
	bg.Drain(time.Second)
	after := runs.Load()
	time.Sleep(50 * time.Millisecond)
	if runs.Load() != after {
		t.Fatal("ran after stop")
	}
}

func TestShutdownWaitsForTheRunningTick(t *testing.T) {
	if db.Current() == nil {
		t.Skip("needs the database TestParity opens")
	}
	var runs atomic.Int32
	release := make(chan struct{})
	stop := jobs.Ticker{Name: "slow", Every: 5 * time.Millisecond, FirstAfter: time.Millisecond, Run: func(context.Context) error {
		runs.Add(1)
		<-release
		return nil
	}}.Start()
	wait(t, func() bool { return runs.Load() == 1 })
	time.Sleep(40 * time.Millisecond)
	if runs.Load() != 1 {
		t.Fatal("overlapped itself")
	}
	stop()
	if bg.Drain(20 * time.Millisecond) {
		t.Fatal("drained while the job runs")
	}
	close(release)
	if !bg.Drain(time.Second) {
		t.Fatal("did not finish")
	}
	if err := jobs.CloseLocks(); err != nil {
		t.Fatal(err)
	}
}
