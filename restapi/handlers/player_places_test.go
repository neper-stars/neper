package handlers

import (
	"context"
	"testing"

	"github.com/jmoiron/sqlx"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"orus.io/orus-io/go-orusapi/database"
	"orus.io/orus-io/go-orusapi/testutils"

	"github.com/neper-stars/neper/fixtures"
	neper "github.com/neper-stars/neper/lib"
	errs "github.com/neper-stars/neper/lib/errors"
	"github.com/neper-stars/neper/migration"
	"github.com/neper-stars/neper/models"
	"github.com/neper-stars/neper/restapi/operations"
	"github.com/neper-stars/neper/sync"
)

const placesSessionID = "merryvsgollumID"

// placesDB has the session of merry (its manager, first player) and gollum (second player)
func placesDB(t *testing.T) (context.Context, *sqlx.DB) {
	t.Helper()
	log := testutils.GetLogger(t)
	ctx := log.WithContext(context.Background())
	testdb := database.GetTestDB(ctx, t, migration.Source)
	t.Cleanup(func() { testdb.Close() })
	syncWorker, err := sync.NewWorker(testdb.DB, log)
	require.NoError(t, err)
	fixtures.LoadFixtureFile(t, syncWorker, "fixtures/merryvsgollum.json")
	fixtures.LoadFixtureFile(t, syncWorker, "fixtures/merry_vs_gollum_ruleset.json")
	return ctx, testdb.DB
}

func execSQL(ctx context.Context, t *testing.T, db *sqlx.DB, query string, args ...any) {
	t.Helper()
	_, err := db.ExecContext(ctx, query, args...)
	require.NoError(t, err)
}

func addBot(ctx context.Context, t *testing.T, db *sqlx.DB, id string, order int) {
	t.Helper()
	// the user and the race of the bots come from the migrations, but the fixtures empty the tables
	execSQL(ctx, t, db, `INSERT INTO user_profile (id, email, state, nickname)
		VALUES ($1, 'system@email', 'inactive', 'system') ON CONFLICT DO NOTHING`, neper.SystemUserID)
	execSQL(ctx, t, db, `INSERT INTO race (id, name_plural, name_singular, user_id, data)
		VALUES ('0', 'random', 'random', $1, 'no data for a bot race') ON CONFLICT DO NOTHING`, neper.SystemUserID)
	execSQL(ctx, t, db, `INSERT INTO session_player_race
		(id, session_id, user_profile_id, race_id, player_order, ready, is_bot, bot_level)
		VALUES ($1, $2, $3, '0', $4, true, true, 2)`, id, placesSessionID, neper.SystemUserID, order)
}

// places returns the ids of the players of a session, in their order
func places(ctx context.Context, t *testing.T, db *sqlx.DB, sessionID string) []string {
	t.Helper()
	var ids []string
	require.NoError(t, db.SelectContext(ctx, &ids,
		"SELECT id FROM session_player_race WHERE session_id = $1 ORDER BY player_order, id", sessionID))
	return ids
}

func order(users ...string) []*models.PlayerOrder {
	var players []*models.PlayerOrder
	for i, user := range users {
		players = append(players, &models.PlayerOrder{UserProfileID: user, PlayerOrder: int64(i)})
	}
	return players
}

func reorder(ctx context.Context, db *sqlx.DB, sessionID string, players []*models.PlayerOrder) error {
	log := *zerolog.Ctx(ctx)
	merry := getTestPrincipal("merryID", false)
	_, err := NewReorderPlayersHandler(&log, db, nil).handle(ctx,
		operations.ReorderPlayersParams{SessionID: sessionID, Players: players}, &merry)
	return err
}

func TestReorderPlayers_OnlyInItsSession(t *testing.T) {
	ctx, db := placesDB(t)
	// the same players in the same order, in a game that is running
	execSQL(ctx, t, db, "INSERT INTO session (id, name, state) VALUES ('running', 'Running', 'started')")
	execSQL(ctx, t, db, `INSERT INTO session_player_race (id, session_id, user_profile_id, race_id, player_order, ready)
		SELECT 'running-' || id, 'running', user_profile_id, race_id, player_order, true FROM session_player_race`)

	require.NoError(t, reorder(ctx, db, placesSessionID, order("gollumID", "merryID")))

	require.Equal(t, []string{"spr2", "spr1"}, places(ctx, t, db, placesSessionID))
	require.Equal(t, []string{"running-spr1", "running-spr2"}, places(ctx, t, db, "running"),
		"the players of another session keep their places")
}

func TestReorderPlayers_OnlyItsPlayers(t *testing.T) {
	ctx, db := placesDB(t)
	for name, players := range map[string][]*models.PlayerOrder{
		"nobody":              order(),
		"a player is missing": order("merryID"),
		"twice the same":      order("merryID", "merryID"),
		"somebody else":       order("merryID", "sauronID"),
		"one too many":        order("gollumID", "merryID", "sauronID"),
		"an empty entry":      {nil, {UserProfileID: "merryID"}},
	} {
		t.Run(name, func(t *testing.T) {
			require.ErrorIs(t, reorder(ctx, db, placesSessionID, players), errs.ErrInvalid)
			require.Equal(t, []string{"spr1", "spr2"}, places(ctx, t, db, placesSessionID))
		})
	}
}

func TestReorderPlayers_OnlyBeforeTheGame(t *testing.T) {
	ctx, db := placesDB(t)
	for _, state := range []string{
		models.SessionStateStarting, models.SessionStateStarted, models.SessionStateArchived,
	} {
		t.Run(state, func(t *testing.T) {
			execSQL(ctx, t, db, "UPDATE session SET state = $1", state)
			require.ErrorIs(t, reorder(ctx, db, placesSessionID, order("gollumID", "merryID")), errs.ErrInvalid)
			require.Equal(t, []string{"spr1", "spr2"}, places(ctx, t, db, placesSessionID))
		})
	}
}

// All bots have the same user: they keep their order among them.
func TestReorderPlayers_WithBots(t *testing.T) {
	ctx, db := placesDB(t)
	addBot(ctx, t, db, "bot1", 2)
	addBot(ctx, t, db, "bot2", 3)
	bot := neper.SystemUserID

	require.NoError(t, reorder(ctx, db, placesSessionID, order("gollumID", bot, "merryID", bot)))
	require.Equal(t, []string{"spr2", "bot1", "spr1", "bot2"}, places(ctx, t, db, placesSessionID))

	var orders []int64
	require.NoError(t, db.SelectContext(ctx, &orders, "SELECT player_order FROM session_player_race ORDER BY player_order"))
	require.Equal(t, []int64{0, 1, 2, 3}, orders)
}
