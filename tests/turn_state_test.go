package tests

import (
	"net/http"
	"testing"

	"github.com/neper-stars/stars-modernclient/engine/game"
	"github.com/stretchr/testify/require"
	"orus.io/orus-io/go-orusapi/testutils"
)

func TestTurnState(t *testing.T) {
	log := testutils.GetLogger(t)
	tester := NewAPITester(t, NewAPITesterConfigUpdater(t, &log, true).UpdateConfig)
	defer tester.Close()
	tester.LoadFixtureFile("../restapi/handlers/fixtures/merryvsgollum.json")
	tester.LoadFixtureFile("../restapi/handlers/fixtures/merryvsgollum_years_files.json")

	const turns = "/api/v1/sessions/merryvsgollumID/turn/"
	status, _ := tester.MustGet(turns + "latest/state")
	require.Equal(t, http.StatusUnauthorized, status)
	// The client is public, and tests do not need it to be there
	status, _ = tester.MustGet("/play/missing.js")
	require.Equal(t, http.StatusNotFound, status)

	var token string
	require.Equal(t, http.StatusOK, tester.MustPostJSON("/api/v1/auth/authenticate", JSONObj{
		"nickname": "gollum",
		"apikey":   "apikeyGollum",
	}, &token))
	defer tester.SetHeader("Authorization", "")
	tester.SetHeader("Authorization", "Bearer "+token)

	var latest, year game.Turn
	require.Equal(t, http.StatusOK, tester.MustGetJSON(turns+"latest/state", &latest))
	require.Equal(t, game.Schema, latest.Schema)
	require.Equal(t, 2417, latest.Year)
	require.Equal(t, 1, latest.Player)
	require.NotEmpty(t, latest.Planets)

	require.Equal(t, http.StatusOK, tester.MustGetJSON(turns+"2414/state", &year))
	require.Equal(t, 2414, year.Year)

	status, _ = tester.MustGet(turns + "2413/state")
	require.Equal(t, http.StatusNotFound, status)
}
