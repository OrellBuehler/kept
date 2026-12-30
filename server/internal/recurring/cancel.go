package recurring

import (
	"cmp"
	"context"
	"slices"

	"github.com/OrellBuehler/kept/server/internal/dates"
	"github.com/OrellBuehler/kept/server/internal/js"
)

// CancelDeadline is a series that can be cancelled until CancelBy.
type CancelDeadline struct {
	SeriesID string `json:"seriesId"`
	Name     string `json:"name"`
	CancelBy string `json:"cancelBy"`
	// InDays is 0 on the last day.
	InDays int `json:"inDays"`
}

// CancelDeadlines is the series to cancel within the next days, the nearest date
// first. A dismissed series is done with, whatever its date.
func CancelDeadlines(ctx context.Context, userID, today string, days int64) ([]CancelDeadline, error) {
	rows, err := seriesRows(ctx, "user_id = ? AND status <> ? AND cancel_by >= ? AND cancel_by <= ?",
		userID, Dismissed, today, dates.AddDays(today, int(days)))
	if err != nil {
		return nil, err
	}
	out := make([]CancelDeadline, len(rows))
	for i, r := range rows {
		out[i] = CancelDeadline{r.ID, r.Name, *r.CancelBy, dates.Between(today, *r.CancelBy)}
	}
	slices.SortFunc(out, func(a, b CancelDeadline) int {
		return cmp.Or(js.Compare(a.CancelBy, b.CancelBy), js.Compare(a.Name, b.Name), js.Compare(a.SeriesID, b.SeriesID))
	})
	return out, nil
}
