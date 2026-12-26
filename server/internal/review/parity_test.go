package review

import (
	"testing"

	"github.com/OrellBuehler/kept/server/internal/parity"
)

func TestParity(t *testing.T) {
	parity.Run(t, parity.Funcs{
		"review/review.defaultReviewYear": DefaultReviewYear,
		"review/review.reviewYears":       ReviewYears,
		"review/review.yearReview":        YearReview,
		"lib/sankey.buildSankeyGraph":     BuildSankeyGraph,
	}, parity.Skip{"lib/sankey.layoutSankey": "drawing geometry the web client computes; the server never lays the graph out"})
}
