package stars

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	errs "github.com/neper-stars/neper/lib/errors"
)

func TestSanityCheckOrders(t *testing.T) {
	read := func(name string) []byte {
		content, err := os.ReadFile(filepath.Join("../../restapi/handlers/fixtures/merryvsgollum", name))
		require.NoError(t, err)
		return content
	}
	turn1, turn2 := read("Game.m1"), read("Game.m2")

	assert.NoError(t, SanityCheckOrders(SubmittedOrders{read("Game.x1"), turn1}))
	assert.NoError(t, SanityCheckOrders(SubmittedOrders{read("Game.x2"), turn2}))

	err := SanityCheckOrders(SubmittedOrders{read("blocking.x1"), turn1})
	require.ErrorIs(t, err, errs.ErrInvalid)
	assert.Contains(t, err.Error(), "battle plan")
	assert.ErrorIs(t, SanityCheckOrders(SubmittedOrders{[]byte("something else"), turn1}), errs.ErrInvalid)

	// our own files being unreadable is not the fault of the player
	err = SanityCheckOrders(SubmittedOrders{read("Game.x1"), read("Game.xy")})
	require.Error(t, err)
	assert.NotErrorIs(t, err, errs.ErrInvalid)
}
