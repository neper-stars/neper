package tests

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image/png"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/posener/wstest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"orus.io/orus-io/go-orusapi/testutils"

	"github.com/neper-stars/neper/lib/notify"
	"github.com/neper-stars/neper/lib/stars"
	"github.com/neper-stars/neper/models"
	"github.com/neper-stars/neper/models/types"
)

// TestTurnFailure verifies what the players and managers receive when the orders of a
// player block the turn generation. Merry is the manager of the session.
func TestTurnFailure(t *testing.T) {
	log := testutils.GetLogger(t)
	updater := NewAPITesterConfigUpdater(t, &log, true)
	updater.WineTimeout = 12
	tester := NewAPITester(t, updater.UpdateConfig)
	defer tester.Close()
	defer tester.SetHeader("Authorization", "")

	tester.LoadFixtureFile("../restapi/handlers/fixtures/merryvsgollum.json")
	tester.LoadFixtureFile("../restapi/handlers/fixtures/merryvsgollum_turn0_files.json")

	readOrder := func(name string) types.Order {
		content, err := os.ReadFile("../restapi/handlers/fixtures/merryvsgollum/" + name) // #nosec G304 -- our own fixtures
		require.NoError(t, err)
		return types.Order{B64Data: stars.B64Encode(content)}
	}
	// The sanity checks refuse these orders when they are submitted: store them directly,
	// to be in the situation where a check is missing.
	stored, err := types.OrderList{readOrder("blocking.x1"), {}}.Value()
	require.NoError(t, err)
	_, err = tester.DB.Exec("UPDATE session_file SET orders = $1 WHERE session_id = 'merryvsgollumID'", stored)
	require.NoError(t, err)

	login := func(nickname, apikey string) string {
		var token string
		require.Equal(t, http.StatusOK, tester.MustPostJSON("/api/v1/auth/authenticate", JSONObj{
			"nickname": nickname, "apikey": apikey,
		}, &token))
		return "Bearer " + token
	}
	listen := func(token string) *websocket.Conn {
		c, _, err := wstest.NewDialer(tester.handler).Dial( //nolint:bodyclose // closed with the connection
			"ws://whatever/api/v1/notifications", http.Header{"Authorization": {token}})
		require.NoError(t, err)
		t.Cleanup(func() { _ = c.Close() })
		return c
	}
	merry, gollum := login("merry", "apikeyMerry"), login("gollum", "apikeyGollum")
	merryNotifications, gollumNotifications := listen(merry), listen(gollum)

	const turnURL = "/api/v1/sessions/merryvsgollumID/turn/2400"
	tester.SetHeader("Authorization", merry)
	require.Equal(t, http.StatusNotFound, tester.MustGetJSON(turnURL+"/failure", nil), "no failure yet")

	// gollum is the last one to submit, this starts the generation
	tester.SetHeader("Authorization", gollum)
	order := readOrder("Game.x2")
	require.Equal(t, http.StatusOK, tester.MustPutJSON(turnURL, &order, nil))

	// nextFailure returns the next turn_failure notification received before the deadline
	nextFailure := func(c *websocket.Conn, wait time.Duration) *notify.TurnFailureMeta {
		_ = c.SetReadDeadline(time.Now().Add(wait))
		for {
			_, message, err := c.ReadMessage()
			if err != nil {
				return nil
			}
			var change notify.ResourceChange
			require.NoError(t, json.Unmarshal(message, &change))
			if *change.Type == notify.ResourceChangeTypeTurnFailure {
				assert.Equal(t, "merryvsgollumID", *change.ID)
				return notify.ParseMetadata[notify.TurnFailureMeta](&change)
			}
		}
	}
	const summary = "The orders of year 2400 could not be used. Blocking: merry (player 1). Passing: gollum (player 2)."
	meta := nextFailure(merryNotifications, time.Minute)
	require.NotNil(t, meta, "the manager must be notified")
	assert.Equal(t, int64(2400), meta.Year)
	assert.Equal(t, summary, meta.Summary)
	assert.Equal(t, []int64{0}, meta.BlockingPlayers)
	assert.Nil(t, nextFailure(gollumNotifications, time.Second), "other players must not be notified")

	assert.Equal(t, http.StatusForbidden, tester.MustGetJSON(turnURL+"/failure", nil), "gollum is not a manager")
	tester.SetHeader("Authorization", merry)
	var failure models.TurnFailure
	require.Equal(t, http.StatusOK, tester.MustGetJSON(turnURL+"/failure", &failure))
	assert.Equal(t, summary, failure.Summary)
	assert.Equal(t, int64(2400), failure.Year)
	assert.WithinDuration(t, time.Now(), time.Time(failure.CreatedAt), time.Minute)

	require.Len(t, failure.Attempts, 4)
	for i, expected := range []types.TurnAttempt{
		{Orders: types.TurnAttemptAllOrders, Result: types.TurnAttemptBlocking},
		{Orders: types.TurnAttemptNoOrders, Result: types.TurnAttemptPassing},
		{Orders: types.TurnAttemptOnePlayer, Result: types.TurnAttemptBlocking, Nickname: "merry"},
		{Orders: types.TurnAttemptOnePlayer, Result: types.TurnAttemptPassing, Nickname: "gollum"},
	} {
		attempt := failure.Attempts[i]
		assert.Equal(t, expected.Orders, attempt.Orders)
		assert.Equal(t, expected.Result, attempt.Result, "attempt %d", i)
		assert.Equal(t, expected.Nickname, attempt.Nickname)
		assert.Empty(t, attempt.Error)
		if expected.Result == types.TurnAttemptPassing {
			assert.Empty(t, attempt.EngineMessage)
			assert.Empty(t, attempt.Screenshot)
			continue
		}
		assert.Contains(t, attempt.EngineMessage, `game.x1 appears to be corrupt`)
		if tester.Config.StarsRunner.Native() {
			assert.Empty(t, attempt.Screenshot, "stars-host has no window")
			continue
		}
		content, err := base64.StdEncoding.DecodeString(attempt.Screenshot)
		require.NoError(t, err)
		picture, err := png.Decode(bytes.NewReader(content))
		require.NoError(t, err)
		// the middle of the screen is inside the window
		r, g, b, _ := picture.At(picture.Bounds().Dx()/2, picture.Bounds().Dy()/2-25).RGBA()
		assert.NotZero(t, r+g+b, "the window of stars! should be visible")
	}

	// the manager discards the blocking orders, then merry can submit again
	good := readOrder("Game.x1")
	assert.NotEqual(t, http.StatusOK, tester.MustPutJSON(turnURL, &good, nil), "merry has already submitted")
	discardMerry := models.TurnUnblockRequest{DiscardOrders: []int64{0}}
	tester.SetHeader("Authorization", gollum)
	require.Equal(t, http.StatusForbidden, tester.MustPostJSON(turnURL+"/unblock", &discardMerry, nil))
	tester.SetHeader("Authorization", merry)
	require.Equal(t, http.StatusNoContent, tester.MustPostJSON(turnURL+"/unblock", &discardMerry, nil))
	assert.Equal(t, http.StatusNotFound, tester.MustGetJSON(turnURL+"/failure", nil))
	require.Equal(t, http.StatusOK, tester.MustPutJSON(turnURL, &good, nil))
	assert.Eventually(t, func() bool {
		return tester.MustGetJSON("/api/v1/sessions/merryvsgollumID/turn/2401", nil) == http.StatusOK
	}, 30*time.Second, 500*time.Millisecond, "the next turn must be generated")
}
