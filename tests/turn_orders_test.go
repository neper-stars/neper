package tests

import (
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/neper-stars/stars-modernclient/engine/game"
	"github.com/stretchr/testify/require"
	"orus.io/orus-io/go-orusapi/testutils"
)

// A game played with JSON only: the state of a turn, the orders, and the state of the next one.
// Needs the path of stars-host in STARS_HOST.
func TestTurnOrders(t *testing.T) {
	if os.Getenv("STARS_HOST") == "" {
		t.Skip("STARS_HOST is not set")
	}
	log := testutils.GetLogger(t)
	tester := NewAPITester(t, NewAPITesterConfigUpdater(t, &log, true).UpdateConfig)
	defer tester.Close()
	tester.LoadFixtureFile("../restapi/handlers/fixtures/merryvsgollum.json")
	// merry already gave orders with a file
	tester.LoadFixtureFile("../restapi/handlers/fixtures/merryvsgollum_turn0_files.json")

	const turns = "/api/v1/sessions/merryvsgollumID/turn/"
	var token string
	require.Equal(t, http.StatusOK, tester.MustPostJSON("/api/v1/auth/authenticate", JSONObj{
		"nickname": "gollum",
		"apikey":   "apikeyGollum",
	}, &token))
	defer tester.SetHeader("Authorization", "")
	tester.SetHeader("Authorization", "Bearer "+token)

	var state game.Turn
	require.Equal(t, http.StatusOK, tester.MustGetJSON(turns+"latest/state", &state))
	require.Equal(t, 2400, state.Year)
	var fleet *game.Fleet
	for i, f := range state.Fleets {
		if f.Owner == state.Player {
			fleet = &state.Fleets[i]
		}
	}
	require.NotNil(t, fleet)

	refused := game.Submission{Schema: state.Schema, Orders: []game.Order{{Rename: &game.Rename{Fleet: 400, Name: "Precious"}}}}
	require.Equal(t, http.StatusBadRequest, tester.MustPutJSON(turns+"2400/orders", refused, nil))
	orders := game.Submission{Schema: state.Schema, Orders: []game.Order{
		{Research: &game.Research{Percent: 27, Current: game.Electronics, Next: game.SameField}},
		{Rename: &game.Rename{Fleet: fleet.Number, Name: "Precious"}},
	}}
	require.Equal(t, http.StatusOK, tester.MustPutJSON(turns+"2400/orders", orders, nil))
	require.Equal(t, http.StatusBadRequest, tester.MustPutJSON(turns+"2400/orders", orders, nil), "only once")

	require.Eventually(t, func() bool {
		return tester.MustGetJSON(turns+"latest/state", &state) == http.StatusOK && state.Year == 2401
	}, 20*time.Second, 100*time.Millisecond)
	require.Equal(t, 27, state.Research.Percent)
	require.Equal(t, game.Electronics, state.Research.Current)
	for _, f := range state.Fleets {
		if f.Owner == state.Player && f.Number == fleet.Number {
			require.Equal(t, "Precious", f.Name)
		}
	}
}
