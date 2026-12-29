package tests

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"orus.io/orus-io/go-orusapi/testutils"

	"github.com/neper-stars/neper/lib/network"
	"github.com/neper-stars/neper/lib/ratelimit"
	"github.com/neper-stars/neper/models"
	"github.com/neper-stars/neper/restapi"
)

// Without a limit, anybody could try API keys all day
func TestSignInsAreLimited(t *testing.T) {
	log := testutils.GetLogger(t)
	limiter := ratelimit.New(0, 2)
	defer limiter.Close()
	trust, err := network.NewTrust(&network.Options{Trusted: "127.0.0.1"})
	require.NoError(t, err)
	tester := NewAPITester(t, NewAPITesterConfigUpdater(t, &log, true).UpdateConfig, func(config restapi.Config) restapi.Config {
		config.SignInLimiter = limiter
		config.Trust = trust
		return config
	})
	defer tester.Close()
	tester.LoadFixtureFile("../restapi/handlers/fixtures/merryvsgollum.json")

	try := func(client, apikey string) int {
		request := httptest.NewRequest(http.MethodPost, "/api/v1/auth/authenticate",
			strings.NewReader(`{"nickname": "merry", "apikey": "`+apikey+`"}`))
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("X-Forwarded-For", "9.9.9.9, "+client)
		request.RemoteAddr = "127.0.0.1:4000"
		return tester.HandleRequest(request).Code
	}
	require.Equal(t, http.StatusUnauthorized, try("203.0.113.5", "guess"))
	require.Equal(t, http.StatusUnauthorized, try("203.0.113.5", "again"))
	require.Equal(t, http.StatusTooManyRequests, try("203.0.113.5", "apikeyMerry"))
	require.Equal(t, http.StatusOK, try("203.0.113.6", "apikeyMerry"), "the others are not blocked")

	// The documentation takes a password
	request := httptest.NewRequest(http.MethodGet, "/api/docs", nil)
	request.SetBasicAuth("merry", "guess")
	request.RemoteAddr = "203.0.113.5:4000"
	require.Equal(t, http.StatusTooManyRequests, tester.HandleRequest(request).Code)
}

// Users who wait for an approval can be members of a session, when a manager took back their approval
func TestPendingUsersOnlyLookAround(t *testing.T) {
	log := testutils.GetLogger(t)
	tester := NewAPITester(t, NewAPITesterConfigUpdater(t, &log, true).UpdateConfig)
	defer tester.Close()
	tester.LoadFixtureFile("../restapi/handlers/fixtures/merryvsgollum.json")
	_, err := tester.DB.Exec("UPDATE user_profile SET state = 'pending' WHERE id = 'merryID'")
	require.NoError(t, err)
	tester.SignIn("merry", "apikeyMerry")

	const session = "/api/v1/sessions/merryvsgollumID"
	for path, verb := range map[string]string{
		session + "/rules":                                "POST",
		session + "/player_race/ready":                    "PUT",
		session + "/player_race/anything":                 "DELETE",
		session + "/turn/2400":                            "PUT",
		session + "/turn/2400/orders":                     "PUT",
		session + "/turn/2400/unblock":                    "POST",
		session + "/player/0/switch_to_ai":                "POST",
		session + "/quit":                                 "POST",
		session:                                           "DELETE",
		"/api/v1/user_profiles/gollumID/reset_apikey":     "POST",
		"/api/v1/user_profiles/merryIDandmore/races/some": "DELETE",
	} {
		status, body := tester.MustDoRequest(verb, path, "{}")
		require.Equal(t, http.StatusForbidden, status, path)
		require.Contains(t, body, "your account must be approved first", path)
	}

	for _, path := range []string{"/api/v1/sessions", session, "/api/v1/user_profiles/merryID/races"} {
		require.Equal(t, http.StatusOK, tester.MustGetJSON(path, nil), path)
	}
	require.Equal(t, http.StatusOK, tester.MustPostJSON("/api/v1/auth/refresh_token", nil, nil))
	require.Equal(t, http.StatusOK, tester.MustPostJSON("/api/v1/user_profiles/merryID/reset_apikey", nil, nil))

	var keys int
	_, err = tester.DB.Exec("INSERT INTO serial_key (key) VALUES ('TESTONLY')")
	require.NoError(t, err)
	var info models.Userinfo
	require.Equal(t, http.StatusOK, tester.MustGetJSON("/api/v1/auth/userinfo", &info))
	require.NoError(t, tester.DB.Get(&keys, "SELECT count(*) FROM user_profile WHERE serial_key IS NOT NULL"))
	require.Zero(t, keys, "serial keys are for approved users")
	require.Empty(t, info.SerialKey)
}

func TestOnlyManagersChangeOthers(t *testing.T) {
	log := testutils.GetLogger(t)
	tester := NewAPITester(t, NewAPITesterConfigUpdater(t, &log, true).UpdateConfig)
	defer tester.Close()
	tester.LoadFixtureFile("../restapi/handlers/fixtures/merryvsgollum.json")
	tester.SignIn("merry", "apikeyMerry")
	status, _ := tester.MustPut("/api/v1/user_profiles/gollumID", `{"nickname": "renamed", "email": "a@b.c"}`)
	require.Equal(t, http.StatusForbidden, status)
}
