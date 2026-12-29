package tests

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"orus.io/orus-io/go-orusapi/testutils"

	"github.com/neper-stars/neper/lib/sessionSubmitter"
	"github.com/neper-stars/neper/models"
	"github.com/neper-stars/neper/restapi/handlers"
)

const (
	deadlineSession = "/api/v1/sessions/merryvsgollumID"
	deadlinePath    = deadlineSession + "/deadline"
)

// deadlineGame has a started game of merry, its manager, and gollum, and a keeper whose clock is in our hands
func deadlineGame(t *testing.T) (*APITester, func(time.Duration)) {
	t.Helper()
	log := testutils.GetLogger(t)
	tester := NewAPITester(t, NewAPITesterConfigUpdater(t, &log, true).UpdateConfig)
	t.Cleanup(tester.Close)
	for _, name := range []string{"merryvsgollum_started", "race_merry", "race_gollum", "merryvsgollum_session_player_race", "merryvsgollum_turn0_files"} {
		tester.LoadFixtureFile("../restapi/handlers/fixtures/" + name + ".json")
	}
	// Nobody has played yet
	_, err := tester.DB.Exec("UPDATE session_file SET orders = '[]'")
	require.NoError(t, err)
	submitter := sessionSubmitter.NewSessionSubmitter(&log, tester.Config.NatsClientConn)
	return tester, func(later time.Duration) {
		now := func() time.Time { return time.Now().Add(later) }
		handlers.NewDeadlineKeeper(&log, tester.DB.DB, submitter, tester.Config.NotifyService, now).Check(context.Background())
	}
}

func deadlineOf(tester *APITester) *models.TurnDeadline {
	var session models.Session
	require.Equal(tester.t, http.StatusOK, tester.MustGetJSON(deadlineSession, &session))
	return session.Deadline
}

func lastYear(tester *APITester) int {
	var year int
	require.NoError(tester.t, tester.DB.Get(&year, "SELECT max(year) FROM session_file"))
	return year
}

// controls gives the kind of AI that replaces each player
func controls(tester *APITester) []string {
	var kinds []string
	require.NoError(tester.t, tester.DB.Select(&kinds,
		"SELECT COALESCE(ai_control_type::text, '') FROM session_player_race ORDER BY player_order"))
	return kinds
}

// play stores orders that are never read: these tests do not generate the turn
func play(tester *APITester, players string) {
	_, err := tester.DB.Exec("UPDATE session_file SET orders = $1", players)
	require.NoError(tester.t, err)
}

func TestDeadlineIsChosenByManagers(t *testing.T) {
	tester, check := deadlineGame(t)
	tester.SignIn("gollum", "apikeyGollum")
	require.Nil(t, deadlineOf(tester))
	require.Equal(t, http.StatusForbidden, tester.MustPutJSON(deadlinePath, JSONObj{"minutes": 60}, nil))
	status, _ := tester.MustDoRequest(http.MethodDelete, deadlinePath, "")
	require.Equal(t, http.StatusForbidden, status)

	tester.SignIn("merry", "apikeyMerry")
	require.Equal(t, http.StatusUnprocessableEntity, tester.MustPutJSON(deadlinePath, JSONObj{"minutes": 1}, nil))
	before := time.Now()
	var chosen models.TurnDeadline
	require.Equal(t, http.StatusOK, tester.MustPutJSON(deadlinePath, JSONObj{"minutes": 60, "replace_missing": true}, &chosen))
	require.NotNil(t, chosen.DueAt)
	require.WithinDuration(t, before.Add(time.Hour), time.Time(*chosen.DueAt), 10*time.Second)
	require.True(t, chosen.ReplaceMissing)

	// The others see it, and a client that does not know it does not erase it
	tester.SignIn("gollum", "apikeyGollum")
	require.Equal(t, int64(60), deadlineOf(tester).Minutes)
	tester.SignIn("merry", "apikeyMerry")
	require.Equal(t, http.StatusOK, tester.MustPutJSON(deadlineSession, JSONObj{
		"name": "renamed", "state": "started", "rules_is_set": true, "members": []string{"gollumID"}, "managers": []string{"merryID"},
	}, nil))
	require.Equal(t, int64(60), deadlineOf(tester).Minutes)

	check(0)
	require.False(t, deadlineOf(tester).Missed)
	status, _ = tester.MustDoRequest(http.MethodDelete, deadlinePath, "")
	require.Equal(t, http.StatusNoContent, status)
	require.Nil(t, deadlineOf(tester))
}

func TestDeadlineWaitsForTheManager(t *testing.T) {
	tester, check := deadlineGame(t)
	tester.SignIn("merry", "apikeyMerry")
	require.Equal(t, http.StatusOK, tester.MustPutJSON(deadlinePath, JSONObj{"minutes": 60}, nil))
	year := lastYear(tester)
	play(tester, `[{"b64_data": "bWVycnk="}, {"b64_data": ""}]`)

	check(2 * time.Hour)
	require.True(t, deadlineOf(tester).Missed)
	require.Equal(t, year, lastYear(tester))

	// More time
	require.Equal(t, http.StatusOK, tester.MustPutJSON(deadlinePath, JSONObj{"minutes": 120}, nil))
	require.False(t, deadlineOf(tester).Missed)
}

func TestDeadlineReplacesMissingPlayers(t *testing.T) {
	tester, check := deadlineGame(t)
	tester.SignIn("merry", "apikeyMerry")
	require.Equal(t, http.StatusOK, tester.MustPutJSON(deadlinePath, JSONObj{"minutes": 60, "replace_missing": true}, nil))
	year := lastYear(tester)

	// Nobody played: AIs cannot continue alone
	check(2 * time.Hour)
	require.True(t, deadlineOf(tester).Missed)
	require.Equal(t, []string{"", ""}, controls(tester))

	// merry plays with the original way to send orders, gollum is still missing
	require.Equal(t, http.StatusOK, tester.MustPutJSON(deadlinePath, JSONObj{"minutes": 60, "replace_missing": true}, nil))
	var state struct {
		Schema int `json:"schema"`
	}
	latest := deadlineSession + "/turn/latest/state"
	require.Equal(t, http.StatusOK, tester.MustGetJSON(latest, &state))
	path := deadlineSession + "/turn/2400/orders"
	require.Equal(t, http.StatusOK, tester.MustPutJSON(path, JSONObj{"schema": state.Schema, "orders": []any{}}, nil))
	check(0)
	require.Equal(t, year, lastYear(tester), "there is time left")

	check(2 * time.Hour)
	replaced := controls(tester)
	require.Empty(t, replaced[0])
	require.NotEmpty(t, replaced[1])
	require.Eventually(t, func() bool { return lastYear(tester) == year+1 }, 10*time.Second, 50*time.Millisecond)

	// The next turn has its own deadline
	next := deadlineOf(tester)
	require.False(t, next.Missed)
	require.True(t, time.Time(*next.DueAt).After(time.Now().Add(50*time.Minute)))
}
