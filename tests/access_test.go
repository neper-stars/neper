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
