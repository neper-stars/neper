package tests

import (
	"bytes"
	"encoding/base64"
	"net/http"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"orus.io/orus-io/go-orusapi/testutils"

	"github.com/neper-stars/neper/lib/registration"
	"github.com/neper-stars/neper/models"
	"github.com/neper-stars/neper/restapi"
	"github.com/neper-stars/neper/testutils/fixtureloader"
)

// TestLogsHaveNoAPIKey does everything that handles an API key, with the most detailed log
func TestLogsHaveNoAPIKey(t *testing.T) {
	log := testutils.GetLogger(t)
	var written bytes.Buffer
	detailed := zerolog.New(zerolog.SyncWriter(&written)).Level(zerolog.TraceLevel)
	tester := NewAPITester(t, NewAPITesterConfigUpdater(t, &log, true).UpdateConfig, func(config restapi.Config) restapi.Config {
		config.Log = detailed
		config.RegistrationOptions = &registration.Options{Enabled: true}
		return config
	})
	defer tester.Close()
	fixtureloader.LoadFile(t, tester.DB.DB, "fixtures/merry_nosession.json", detailed)

	var token string
	require.Equal(t, http.StatusOK, tester.MustPostJSON("/api/v1/auth/authenticate", JSONObj{
		"nickname": "Merry", "apikey": "apikeyMerry",
	}, &token))
	require.Equal(t, http.StatusUnauthorized, tester.MustPostJSON("/api/v1/auth/authenticate", JSONObj{
		"nickname": "Merry", "apikey": "apikeyMistyped",
	}, nil))
	var registered models.RegistrationResult
	require.Equal(t, http.StatusCreated, tester.MustPostJSON("/api/v1/auth/register", JSONObj{
		"nickname": "Pippin", "email": "pippin@shire.com",
	}, &registered))

	basic := base64.StdEncoding.EncodeToString([]byte("Merry:apikeyMerry"))
	for _, header := range []string{"Basic " + basic, "apikeyMerry"} {
		tester.SetHeader("Authorization", header)
		require.Equal(t, http.StatusUnauthorized, tester.MustGetJSON("/api/v1/auth/userinfo", nil))
	}
	tester.SetHeader("Authorization", "Bearer "+token)
	require.Equal(t, http.StatusOK, tester.MustGetJSON("/api/v1/auth/userinfo", nil))
	var reset models.ApikeyReset
	require.Equal(t, http.StatusOK, tester.MustPostJSON("/api/v1/user_profiles/merryID/reset_apikey", nil, &reset))

	text := written.String()
	require.Contains(t, text, "SQL: ", "the queries are in this log")
	require.NotEmpty(t, registered.Apikey)
	require.NotEmpty(t, reset.Apikey)
	for what, secret := range map[string]string{
		"key":                 "apikeyMerry",
		"mistyped key":        "apikeyMistyped",
		"key in basic header": basic,
		"key of registration": registered.Apikey,
		"key after a reset":   reset.Apikey,
		"token":               token,
	} {
		assert.NotContains(t, text, secret, what)
	}
}
