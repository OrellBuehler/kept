package main

import (
	"context"

	"github.com/OrellBuehler/kept/server/internal/dist"
	"github.com/OrellBuehler/kept/server/internal/web"

	// The pages register themselves.
	_ "github.com/OrellBuehler/kept/server/internal/pages/backup"
	_ "github.com/OrellBuehler/kept/server/internal/pages/bills"
	_ "github.com/OrellBuehler/kept/server/internal/pages/budgets"
	_ "github.com/OrellBuehler/kept/server/internal/pages/invest"
	_ "github.com/OrellBuehler/kept/server/internal/pages/settings"
	_ "github.com/OrellBuehler/kept/server/internal/pages/tokens"
)

// commands besides serving, by name.
var commands = map[string]func(args []string) int{}

func assets() web.Assets { return dist.Assets() }

// startJobs starts the scheduled work and returns what stops it, in order.
func startJobs(ctx context.Context) (stops []func()) { return nil }
