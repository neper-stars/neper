package stars

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/neper-stars/neper/models/types"
)

func TestSummarizeFailure(t *testing.T) {
	timeout := &TurnTimeoutError{EngineMessage: "corrupt"}
	player := func(order int64, name string, err error) types.TurnAttempt {
		a := newTurnAttempt(types.TurnAttemptOnePlayer, err)
		a.PlayerOrder, a.Nickname = &order, name
		return a
	}
	all := newTurnAttempt(types.TurnAttemptAllOrders, timeout)
	none := newTurnAttempt(types.TurnAttemptNoOrders, nil)

	for _, tt := range []struct {
		name     string
		attempts []types.TurnAttempt
		expected string
	}{
		{"one player blocks", []types.TurnAttempt{all, none, player(0, "merry", timeout), player(1, "gollum", nil)},
			"The orders of year 2400 could not be used. Blocking: merry (player 1). Passing: gollum (player 2)."},
		{"all players block", []types.TurnAttempt{all, none, player(0, "merry", timeout), player(1, "gollum", errors.New("other"))},
			"The orders of year 2400 could not be used. Blocking: merry (player 1), gollum (player 2)."},
		{"nobody blocks alone", []types.TurnAttempt{all, none, player(0, "merry", nil)},
			"The orders of year 2400 could not be used: the orders of each player pass alone, they only block together or the problem was temporary."},
		{"the game itself blocks", []types.TurnAttempt{all, newTurnAttempt(types.TurnAttemptNoOrders, timeout)},
			"The orders of year 2400 could not be used: stars! fails even without any orders, so no player is responsible."},
	} {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.expected, summarizeFailure(2400, tt.attempts))
		})
	}
}
