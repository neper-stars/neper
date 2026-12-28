package tests

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
	"orus.io/orus-io/go-orusapi/database"
	"orus.io/orus-io/go-orusapi/testutils"

	"github.com/neper-stars/neper/models"
)

// TestRacesOfOthers checks that the race is one of the user of the path
func TestRacesOfOthers(t *testing.T) {
	log := testutils.GetLogger(t)
	tester := NewAPITester(t, NewAPITesterConfigUpdater(t, &log, true).UpdateConfig)
	defer tester.Close()
	for _, name := range []string{"sessions", "gandalf", "merry_nosession", "gondor_members"} {
		tester.LoadFixtureFile("fixtures/" + name + ".json")
	}
	sqlH := database.NewSQLHelper(context.Background(), tester.DB.DB, log)
	const bot = "1"
	for id, owner := range map[string]string{"hobbits": "merryID", "humans": "boromirID", bot: "gandalfID"} {
		_, err := sqlH.Insert(&models.RaceDB{Race: models.Race{ID: id, UserID: owner, NameSingular: id, NamePlural: id}})
		require.NoError(t, err)
	}
	do := func(method, path string) int {
		status, _ := tester.MustDoRequest(method, "/api/v1/user_profiles/"+path, "")
		return status
	}

	tester.SignIn("Merry", "apikeyMerry")
	for _, method := range []string{http.MethodGet, http.MethodDelete} {
		require.Equal(t, http.StatusNotFound, do(method, "merryID/races/humans"), method)
		require.Equal(t, http.StatusForbidden, do(method, "boromirID/races/humans"), method)
	}
	require.Equal(t, http.StatusForbidden, do(http.MethodDelete, "merryID/races/"+bot))
	require.Equal(t, http.StatusOK, do(http.MethodGet, "merryID/races/hobbits"))
	require.Equal(t, http.StatusNoContent, do(http.MethodDelete, "merryID/races/hobbits"))

	tester.SignIn("GandalfTheGrey", "apikeyGandalf")
	require.Equal(t, http.StatusForbidden, do(http.MethodDelete, "gandalfID/races/"+bot), "not even a manager")
	require.Equal(t, http.StatusOK, do(http.MethodGet, "gandalfID/races/"+bot))
	require.Equal(t, http.StatusOK, do(http.MethodGet, "boromirID/races/humans"))
	require.Equal(t, http.StatusNoContent, do(http.MethodDelete, "boromirID/races/humans"))
}
