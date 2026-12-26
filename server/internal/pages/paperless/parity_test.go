package paperless

import (
	"testing"

	"github.com/OrellBuehler/kept/server/internal/paperless"
	"github.com/OrellBuehler/kept/server/internal/parity"
)

func TestParity(t *testing.T) {
	parity.OnReset(paperless.ResetWebhookState)
	paperless.RetryDelays = nil
	skip := parity.Skip{}
	// Calls that need answers from Paperless.
	for _, id := range []string{
		"TGa1PpMPLkCn2vswxwWm3jqd",
		"P27yEVzhhZ4TEQoh_kiQh_4G",
		"9haTMoCR8OU6riGuInz9PYCT",
		"0vUcQY6ON5BDyl7IoasYSjJ3",
		"d0bwm4lyuNOyFQNGWADx37av",
		"qoaUDSOGkCiKPXnbolyhevCo",
		"uM7m-zQDc8ieGAGHLo1fk0Lf",
		"V3yf48OBJUfwX6mwChWcwQma",
		"qEw_ohpAlq8qVQhCeoC9yqyH",
		"Hu84tqqemsSVz0T2q3AIUwka",
		"_ttIrcOKIHAc5eoGdx-mIOWT",
		"RwObGXxpV0oLTIvDV7XaRQU0",
		"zxNR3uY5tKashapaniszbQZn",
		"gvsvN0T2e2fn6aqUrabShqRk",
		"SYnDpiUAZW8XIF1VVkZJjYoO",
		"Jff_HYvIcA3eO_xThdVlLlLf",
		"Lukt_NWeCIIAJWWnPf8vR9X5",
		"deeeFFy2-U1Qtb9RrGhVJtb9",
		"guwB2KCguGkix7chaeAocA_C",
		"Omz1hZfgc6YDVkr5kbRKhYxC",
		"UTBj1lJdDr0TSdOznS8mXWyz",
	} {
		skip[id] = "the answers come from a fake Paperless server inside the recording process; covered by the tests against a fake server"
	}
	parity.RunRoutes(t, skip, "(app)/settings/paperless*", "api/public/paperless*")
}
