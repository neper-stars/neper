package handlers

import (
	"testing"

	"github.com/stretchr/testify/require"
	"orus.io/orus-io/go-orusapi/testutils"

	errs "github.com/neper-stars/neper/lib/errors"
	"github.com/neper-stars/neper/lib/stars"
	"github.com/neper-stars/neper/restapi/operations"
)

func TestGameCreateHandler_BotAddedFirst(t *testing.T) {
	ctx, db := placesDB(t)
	execSQL(ctx, t, db, "UPDATE session_player_race SET player_order = player_order + 1")
	addBot(ctx, t, db, "bot", 0)
	require.Equal(t, []string{"bot", "spr1", "spr2"}, places(ctx, t, db, placesSessionID))

	log := testutils.GetLogger(t)
	runner := stars.GetTestStarsRunner(t, &log)
	merry := getTestPrincipal("merryID", false)
	files, err := NewGameCreateHandler(&log, db, runner, nil).handle(ctx,
		operations.GameCreateParams{SessionID: placesSessionID}, &merry)
	require.NoError(t, err)
	require.NotEmpty(t, files.Turn.Turn)

	require.Equal(t, []string{"spr1", "bot", "spr2"}, places(ctx, t, db, placesSessionID),
		"the first human player takes the first place, the others keep their order")
}

func TestGameCreateHandler_OnlyBots(t *testing.T) {
	ctx, db := placesDB(t)
	execSQL(ctx, t, db, "DELETE FROM session_player_race")
	addBot(ctx, t, db, "bot1", 0)
	addBot(ctx, t, db, "bot2", 1)

	log := testutils.GetLogger(t)
	merry := getTestPrincipal("merryID", false)
	_, err := NewGameCreateHandler(&log, db, nil, nil).handle(ctx,
		operations.GameCreateParams{SessionID: placesSessionID}, &merry)
	require.ErrorIs(t, err, errs.ErrPreconditionFailed)
}
