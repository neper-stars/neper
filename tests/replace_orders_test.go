package tests

import (
	"net/http"
	"testing"
	"time"

	"github.com/neper-stars/stars-modernclient/engine/game"
	"github.com/stretchr/testify/require"
	"orus.io/orus-io/go-orusapi/testutils"
)

// Players can correct a mistake while the others play, and it is their last orders that count
func TestReplaceOrders(t *testing.T) {
	log := testutils.GetLogger(t)
	tester := NewAPITester(t, NewAPITesterConfigUpdater(t, &log, true).UpdateConfig)
	defer tester.Close()
	tester.LoadFixtureFile("../restapi/handlers/fixtures/merryvsgollum.json")
	tester.LoadFixtureFile("../restapi/handlers/fixtures/merryvsgollum_turn0_files.json")
	_, err := tester.DB.Exec("UPDATE session_file SET orders = '[]'")
	require.NoError(t, err)

	const turns = "/api/v1/sessions/merryvsgollumID/turn/"
	const orders = turns + "2400/orders"
	research := func(percent int) game.Submission {
		return game.Submission{Schema: game.Schema, Orders: []game.Order{
			{Research: &game.Research{Percent: percent, Current: game.Electronics, Next: game.SameField}},
		}}
	}
	tester.SignIn("gollum", "apikeyGollum")
	require.Equal(t, http.StatusOK, tester.MustPutJSON(orders, research(21), nil))
	require.Equal(t, http.StatusConflict, tester.MustPutJSON(orders, research(22), nil), "not by accident")
	require.Equal(t, http.StatusOK, tester.MustPutJSON(orders+"?replace=true", research(33), nil))

	tester.SignIn("merry", "apikeyMerry")
	require.Equal(t, http.StatusOK, tester.MustPutJSON(orders+"?replace=true", research(15), nil), "nothing to replace")

	tester.SignIn("gollum", "apikeyGollum")
	var state game.Turn
	require.Eventually(t, func() bool {
		return tester.MustGetJSON(turns+"latest/state", &state) == http.StatusOK && state.Year == 2401
	}, 20*time.Second, 100*time.Millisecond)
	require.Equal(t, 33, state.Research.Percent)
	require.Equal(t, http.StatusBadRequest, tester.MustPutJSON(orders+"?replace=true", research(44), nil), "too late")
}
