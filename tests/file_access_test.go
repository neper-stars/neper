package tests

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/posener/wstest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"orus.io/orus-io/go-orusapi/testutils"

	"github.com/neper-stars/neper/lib/notify"
	"github.com/neper-stars/neper/models"
)

// TestFileAccess verifies that a player is informed when the manager downloads the files of
// all players. Merry is the manager of the session, and plays too.
func TestFileAccess(t *testing.T) {
	log := testutils.GetLogger(t)
	tester := NewAPITester(t, NewAPITesterConfigUpdater(t, &log, true).UpdateConfig)
	defer tester.Close()
	defer tester.SetHeader("Authorization", "")

	tester.LoadFixtureFile("../restapi/handlers/fixtures/merryvsgollum.json")
	tester.LoadFixtureFile("../restapi/handlers/fixtures/merryvsgollum_turn0_files.json")

	login := func(nickname, apikey string) string {
		var token string
		require.Equal(t, http.StatusOK, tester.MustPostJSON("/api/v1/auth/authenticate", JSONObj{
			"nickname": nickname, "apikey": apikey,
		}, &token))
		return "Bearer " + token
	}
	merry, gollum := login("merry", "apikeyMerry"), login("gollum", "apikeyGollum")
	c, _, err := wstest.NewDialer(tester.handler).Dial( //nolint:bodyclose // closed with the connection
		"ws://whatever/api/v1/notifications", http.Header{"Authorization": {gollum}})
	require.NoError(t, err)
	defer func() { _ = c.Close() }()

	const sessionURL = "/api/v1/sessions/merryvsgollumID"
	tester.SetHeader("Authorization", merry)
	// Looking for a failure of the current turn does not inform anyone
	require.Equal(t, http.StatusNotFound, tester.MustGetJSON(sessionURL+"/turn/latest/failure", nil))
	var accesses []models.FileAccess
	require.Equal(t, http.StatusOK, tester.MustGetJSON(sessionURL+"/file_accesses", &accesses))
	require.Empty(t, accesses)

	require.Equal(t, http.StatusOK, tester.MustGetJSON(sessionURL+"/files", nil))

	_ = c.SetReadDeadline(time.Now().Add(10 * time.Second))
	_, message, err := c.ReadMessage()
	require.NoError(t, err, "gollum must be notified")
	var change notify.ResourceChange
	require.NoError(t, json.Unmarshal(message, &change))
	assert.Equal(t, notify.ResourceChangeTypeFileAccess, *change.Type)
	assert.Equal(t, "merryvsgollumID", *change.ID)
	assert.Equal(t, &notify.FileAccessMeta{UserProfileID: "merryID", Nickname: "merry", Year: 2400},
		notify.ParseMetadata[notify.FileAccessMeta](&change))

	tester.SetHeader("Authorization", gollum)
	require.Equal(t, http.StatusForbidden, tester.MustGetJSON(sessionURL+"/files", nil))
	require.Equal(t, http.StatusOK, tester.MustGetJSON(sessionURL+"/file_accesses", &accesses))
	require.Len(t, accesses, 1)
	assert.Equal(t, "merry", accesses[0].Nickname)
}
