package main

import (
	"context"
	"log"
	"os"

	"github.com/OrellBuehler/kept/server/internal/auth"
	"github.com/OrellBuehler/kept/server/internal/backup"
	"github.com/OrellBuehler/kept/server/internal/bg"
	"github.com/OrellBuehler/kept/server/internal/bills"
	"github.com/OrellBuehler/kept/server/internal/dist"
	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/externalapi"
	"github.com/OrellBuehler/kept/server/internal/imports"
	"github.com/OrellBuehler/kept/server/internal/inbox"
	"github.com/OrellBuehler/kept/server/internal/marketdata"
	"github.com/OrellBuehler/kept/server/internal/notifications"
	"github.com/OrellBuehler/kept/server/internal/oauth"
	"github.com/OrellBuehler/kept/server/internal/paperless"
	"github.com/OrellBuehler/kept/server/internal/reminders"
	"github.com/OrellBuehler/kept/server/internal/storage"
	"github.com/OrellBuehler/kept/server/internal/web"

	// The pages and the MCP server register themselves.
	_ "github.com/OrellBuehler/kept/server/internal/mcp"
	_ "github.com/OrellBuehler/kept/server/internal/pages/accounts"
	_ "github.com/OrellBuehler/kept/server/internal/pages/auth"
	_ "github.com/OrellBuehler/kept/server/internal/pages/backup"
	_ "github.com/OrellBuehler/kept/server/internal/pages/bills"
	_ "github.com/OrellBuehler/kept/server/internal/pages/budgets"
	_ "github.com/OrellBuehler/kept/server/internal/pages/changes"
	_ "github.com/OrellBuehler/kept/server/internal/pages/health"
	_ "github.com/OrellBuehler/kept/server/internal/pages/home"
	_ "github.com/OrellBuehler/kept/server/internal/pages/imports"
	_ "github.com/OrellBuehler/kept/server/internal/pages/invest"
	_ "github.com/OrellBuehler/kept/server/internal/pages/paperless"
	_ "github.com/OrellBuehler/kept/server/internal/pages/planning"
	_ "github.com/OrellBuehler/kept/server/internal/pages/reports"
	_ "github.com/OrellBuehler/kept/server/internal/pages/settings"
	_ "github.com/OrellBuehler/kept/server/internal/pages/tokens"
)

// commands besides serving, by name.
var commands = map[string]func(args []string) error{
	"reset-password": func(args []string) error { return auth.ResetPasswordCommand(args, os.Stdin, os.Stdout) },
}

func assets() web.Assets { return dist.Assets() }

// startJobs does the housekeeping of a start in the background, starts the
// scheduled work and returns what stops it, in order.
func startJobs(ctx context.Context) (stops []func(), err error) {
	imports.StartPendingSweep(ctx)
	stops = append(stops, bills.StartDocumentSweep())
	bg.Go(ctx, func(ctx context.Context) error {
		if _, err := storage.SweepStaleTemp(); err != nil {
			log.Printf("storage temp cleanup failed: %s", errs.Describe(err))
		}
		if err := externalapi.SweepOrphanedLinks(ctx); err != nil {
			log.Printf("external link cleanup failed: %s", errs.Describe(err))
		}
		auth.WarmDummyHash()
		return nil
	})
	start := func(register func() (func(), error)) {
		if err != nil {
			return
		}
		var stop func()
		if stop, err = register(); err == nil && stop != nil {
			stops = append(stops, stop)
		}
	}
	start(backup.Register)
	start(inbox.Start)
	marketdata.Register()
	stops = append(stops, paperless.Start(), marketdata.Unregister)
	start(func() (func(), error) { return notifications.Register(reminders.GatherFacts) })
	stops = append(stops, oauth.RegisterSweep(), bills.StartHeldDocumentSweep())
	return stops, err
}
