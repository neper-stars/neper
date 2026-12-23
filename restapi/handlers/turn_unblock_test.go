package handlers

import (
	"context"
	"testing"
	"time"

	"github.com/go-openapi/strfmt"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/dgrijalva/jwt-go.v3"
	"orus.io/orus-io/go-orusapi/database"
	"orus.io/orus-io/go-orusapi/testutils"

	"github.com/neper-stars/neper/fixtures"
	errs "github.com/neper-stars/neper/lib/errors"
	"github.com/neper-stars/neper/lib/notify"
	"github.com/neper-stars/neper/lib/sessionSubmitter"
	"github.com/neper-stars/neper/migration"
	"github.com/neper-stars/neper/models"
	"github.com/neper-stars/neper/models/types"
	"github.com/neper-stars/neper/restapi/operations"
	"github.com/neper-stars/neper/sync"
)

func TestTurnUnblockHandler(t *testing.T) {
	log := testutils.GetLogger(t)
	ctx := log.WithContext(context.Background())
	testdb := database.GetTestDB(ctx, t, migration.Source)
	defer testdb.Close()

	syncWorker, err := sync.NewWorker(testdb.DB, log)
	require.NoError(t, err)
	// merry (player 0) is the manager of the session, gollum is player 1
	fixtures.LoadFixtureFile(t, syncWorker, "fixtures/merryvsgollum.json")
	fixtures.LoadFixtureFile(t, syncWorker, "fixtures/merryvsgollum_turn0_files.json")

	const sessionID, year = "merryvsgollumID", int64(2400)
	sqlH := database.NewSQLHelper(ctx, testdb.DB, log)
	submitter := sessionSubmitter.NewTestSessionSubmitter(&log)
	notifications := notify.NewTestNotifyService(&log)
	handler := NewTurnUnblockHandler(testdb.DB, submitter, notifications)

	unblock := func(userID string, year int64, discard ...int64) error {
		return handler.handle(ctx, operations.TurnUnblockParams{
			SessionID: sessionID, Year: year,
			UnblockRequest: &models.TurnUnblockRequest{DiscardOrders: discard},
		}, &models.Principal{StandardClaims: jwt.StandardClaims{
			Subject:   userID,
			ExpiresAt: time.Now().Add(time.Minute).Unix(),
		}})
	}
	orders := func() types.OrderList {
		var files models.SessionFilesDB
		require.NoError(t, sqlH.GetBy(&files, "session_id", sessionID))
		return files.Orders
	}
	// block puts the game in the state it has when everyone submitted and stars! failed
	block := func(t *testing.T) {
		t.Helper()
		stored, err := types.OrderList{{B64Data: "bWVycnk="}, {B64Data: "Z29sbHVt"}}.Value()
		require.NoError(t, err)
		_, err = testdb.Exec("UPDATE session_file SET orders = $1", stored)
		require.NoError(t, err)
		_, err = testdb.Exec("DELETE FROM turn_failure")
		require.NoError(t, err)
		_, err = sqlH.Insert(&models.TurnFailureDB{TurnFailure: models.TurnFailure{
			ID: "failureID", SessionID: sessionID, Year: year, CreatedAt: strfmt.DateTime(time.Now()),
		}})
		require.NoError(t, err)
		submitter.Msgs = nil
		notifications.Clear()
	}
	unchanged := func(t *testing.T) {
		t.Helper()
		assert.Equal(t, "bWVycnk=", orders()[0].B64Data)
		assert.Equal(t, "Z29sbHVt", orders()[1].B64Data)
		assert.Empty(t, submitter.Msgs)
		assert.Empty(t, notifications.Messages)
	}

	t.Run("managers_only", func(t *testing.T) {
		block(t)
		require.ErrorIs(t, unblock("gollumID", year, 0), errs.ErrForbidden)
		unchanged(t)
	})

	t.Run("only_a_blocked_turn", func(t *testing.T) {
		block(t)
		require.ErrorIs(t, unblock("merryID", year-1, 0), errs.ErrPreconditionFailed)
		_, err := testdb.Exec("DELETE FROM turn_failure")
		require.NoError(t, err)
		require.ErrorIs(t, unblock("merryID", year, 0), errs.ErrPreconditionFailed)
		unchanged(t)
	})

	t.Run("unknown_player", func(t *testing.T) {
		block(t)
		require.ErrorIs(t, unblock("merryID", year, 0, 12), errs.ErrInvalid)
		require.ErrorIs(t, unblock("merryID", year, -1), errs.ErrInvalid)
		unchanged(t)
		require.NoError(t, unblock("merryID", year), "the turn is still blocked after a refusal")
	})

	t.Run("discard_the_orders_of_a_player", func(t *testing.T) {
		block(t)
		require.NoError(t, unblock("merryID", year, 0))
		assert.Empty(t, orders()[0].B64Data)
		assert.Equal(t, "Z29sbHVt", orders()[1].B64Data, "the others do not have to submit again")
		assert.Empty(t, submitter.Msgs, "merry has to submit first")

		require.Len(t, notifications.Messages, 2)
		assert.Equal(t, notify.ResourceChangeTypeTurnFailure, *notifications.Messages[0].Type)
		assert.Equal(t, notify.ResourceChangeActionDeleted, *notifications.Messages[0].Action)
		assert.Equal(t, notify.ResourceChangeTypeOrderStatus, *notifications.Messages[1].Type)

		require.ErrorIs(t, unblock("merryID", year, 1), errs.ErrPreconditionFailed, "not blocked anymore")
		assert.Equal(t, "Z29sbHVt", orders()[1].B64Data)
	})

	t.Run("try_again_with_the_same_orders", func(t *testing.T) {
		block(t)
		require.NoError(t, unblock("merryID", year))
		assert.Equal(t, "bWVycnk=", orders()[0].B64Data)
		assert.Len(t, submitter.Msgs, 1)
	})

	t.Run("a_player_under_AI_control_does_not_submit", func(t *testing.T) {
		block(t)
		_, err := testdb.Exec("UPDATE session_player_race SET ai_control_type = 'CA' WHERE player_order = 1")
		require.NoError(t, err)
		require.NoError(t, unblock("merryID", year, 1))
		assert.Empty(t, orders()[1].B64Data)
		assert.Len(t, submitter.Msgs, 1)
	})
}
