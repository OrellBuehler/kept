package goals

import (
	"context"
	"testing"

	"github.com/OrellBuehler/kept/server/internal/parity"
)

func TestParity(t *testing.T) {
	parity.Run(t, parity.Funcs{
		"goals/goals.createGoal": func(ctx context.Context, userID string, in Input, today string) (map[string]string, error) {
			id, err := CreateGoal(ctx, userID, in, today)
			return map[string]string{"id": id}, err
		},
		"lib/savings-goals.goalProgress":      GoalProgress,
		"lib/savings-goals.isGoalAccountType": IsGoalAccountType,
		"lib/savings-goals.monthsUntil":       MonthsUntil,
	}, nil)
}
