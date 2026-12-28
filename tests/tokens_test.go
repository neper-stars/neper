package tests

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
	"orus.io/orus-io/go-orusapi/testutils"

	"github.com/neper-stars/neper/models"
)

// TestRenewedTokens checks that a renewed token has the rights of today, not those of the first one
func TestRenewedTokens(t *testing.T) {
	log := testutils.GetLogger(t)
	tester := NewAPITester(t, NewAPITesterConfigUpdater(t, &log, true).UpdateConfig)
	defer tester.Close()
	for _, name := range []string{"sessions", "gandalf", "merry_nosession"} {
		tester.LoadFixtureFile("fixtures/" + name + ".json")
	}
	const renew = "/api/v1/auth/refresh_token"
	const forManagers = "/api/v1/pending_registrations"

	tester.SignIn("GandalfTheGrey", "apikeyGandalf")
	var token string
	require.Equal(t, http.StatusOK, tester.MustPostJSON(renew, nil, &token))
	tester.SetHeader("Authorization", "Bearer "+token)
	require.Equal(t, http.StatusOK, tester.MustGetJSON(forManagers, nil))
	_, err := tester.DB.Exec("UPDATE user_profile SET is_manager = false WHERE id = 'gandalfID'")
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, tester.MustPostJSON(renew, nil, &token))
	tester.SetHeader("Authorization", "Bearer "+token)
	require.Equal(t, http.StatusForbidden, tester.MustGetJSON(forManagers, nil))

	tester.SignIn("Merry", "apikeyMerry")
	var reset models.ApikeyReset
	require.Equal(t, http.StatusOK, tester.MustPostJSON("/api/v1/user_profiles/merryID/reset_apikey", nil, &reset))
	require.Equal(t, http.StatusForbidden, tester.MustPostJSON(renew, nil, nil), "signed in with the old key")
	tester.SignIn("Merry", reset.Apikey)
	require.Equal(t, http.StatusOK, tester.MustPostJSON(renew, nil, nil))
}
