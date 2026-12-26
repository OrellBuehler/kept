package importers

import (
	"crypto/sha256"
	"encoding/hex"
	"strconv"

	"github.com/OrellBuehler/kept/server/internal/js"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
)

// draft is a parsed booking with the id it would get on its own, before
// duplicates are told apart.
type draft struct {
	tx           NormalizedTransaction
	baseID       string
	legacyBaseID string
}

func hashParts(parts ...any) string {
	sum := sha256.Sum256(jsonx.Marshal(parts))
	return hex.EncodeToString(sum[:])
}

// counterpartyKey is the IBAN, else a short hash of the case- and
// spacing-normalised name, else "".
func counterpartyKey(name, iban *string) string {
	if iban != nil {
		return *iban
	}
	n := js.Trim(js.CollapseSpace(js.Lower(deref(name))))
	if n == "" {
		return ""
	}
	return "n-" + hashParts(n)[:16]
}

// assignExternalIDs gives identical ids within one statement (e.g. two identical
// bookings on the same day) an occurrence suffix `#2`, `#3`, ... in file order,
// so real duplicates are kept apart yet remain stable as long as overlapping
// files contain the same identical bookings. Pass the same map for statements
// that continue each other (pages of one statement).
func assignExternalIDs(drafts []draft, seen map[string]int) []NormalizedTransaction {
	occurrence := func(id, scope string) string {
		key := scope + "|" + id
		seen[key]++
		if n := seen[key]; n > 1 {
			return id + "#" + strconv.Itoa(n)
		}
		return id
	}
	out := make([]NormalizedTransaction, 0, len(drafts))
	for _, d := range drafts {
		tx := d.tx
		tx.ExternalID = occurrence(d.baseID, "id")
		if d.legacyBaseID != "" {
			tx.LegacyExternalIDs = []string{occurrence(d.legacyBaseID, "legacy")}
		}
		out = append(out, tx)
	}
	return out
}
