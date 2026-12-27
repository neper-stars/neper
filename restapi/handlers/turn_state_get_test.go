package handlers

import (
	"context"
	"testing"

	"github.com/neper-stars/stars-modernclient/engine/game"
	"github.com/stretchr/testify/require"
	"gopkg.in/dgrijalva/jwt-go.v3"
	"orus.io/orus-io/go-orusapi/database"
	"orus.io/orus-io/go-orusapi/testutils"

	"github.com/neper-stars/neper/fixtures"
	errs "github.com/neper-stars/neper/lib/errors"
	"github.com/neper-stars/neper/migration"
	"github.com/neper-stars/neper/models"
	"github.com/neper-stars/neper/sync"
)

func TestTurnStateGetHandler(t *testing.T) {
	log := testutils.GetLogger(t)
	ctx := log.WithContext(context.Background())
	testdb := database.GetTestDB(ctx, t, migration.Source)
	defer testdb.Close()

	syncWorker, err := sync.NewWorker(testdb.DB, log)
	require.NoError(t, err)
	fixtures.LoadFixtureFile(t, syncWorker, "fixtures/merryvsgollum.json")

	const session = "merryvsgollumID"
	user := func(id string, manager bool) *models.Principal {
		return &models.Principal{StandardClaims: jwt.StandardClaims{Subject: id}, IsGlobalManager: manager}
	}
	get := func(id string, year int64) *game.Turn {
		t.Helper()
		state, err := getTurnState(ctx, testdb.DB, session, &year, user(id, false))
		require.NoError(t, err)
		require.Equal(t, session, state.ID)
		require.Equal(t, int(year), state.Year)
		return state
	}
	// Years in which the player saw planets for the last time
	reported := func(state *game.Turn) map[int]bool {
		years := map[int]bool{}
		for _, planet := range state.Planets {
			if planet.Reported != nil {
				years[*planet.Reported] = true
			}
		}
		return years
	}

	_, err = getTurnState(ctx, testdb.DB, session, nil, user("merryID", false))
	require.ErrorIs(t, err, errs.ErrNotFound, "the game is not started")

	fixtures.LoadFixtureFile(t, syncWorker, "fixtures/merryvsgollum_years_files.json")

	t.Run("each_player_gets_their_own_turn", func(t *testing.T) {
		require.Equal(t, 0, get("merryID", 2417).Player)
		require.Equal(t, 1, get("gollumID", 2417).Player)
	})

	t.Run("latest", func(t *testing.T) {
		state, err := getTurnState(ctx, testdb.DB, session, nil, user("merryID", false))
		require.NoError(t, err)
		require.Equal(t, get("merryID", 2417), state)
	})

	t.Run("earlier_years_are_remembered_and_later_ones_are_not_told", func(t *testing.T) {
		require.Contains(t, reported(get("merryID", 2417)), 2412)
		require.Equal(t, map[int]bool{2412: true}, reported(get("merryID", 2412)))
	})

	t.Run("year_without_turn", func(t *testing.T) {
		for _, year := range []int64{2400, 2413, 2418} {
			_, err := getTurnState(ctx, testdb.DB, session, &year, user("merryID", false))
			require.ErrorIs(t, err, errs.ErrNotFound)
		}
	})

	t.Run("only_players", func(t *testing.T) {
		_, err := getTurnState(ctx, testdb.DB, session, nil, user("randomUserID", false))
		require.ErrorIs(t, err, errs.ErrForbidden)
		_, err = getTurnState(ctx, testdb.DB, session, nil, user("randomUserID", true))
		require.ErrorIs(t, err, errs.ErrForbidden, "a manager who does not play has no turn")
	})
}
