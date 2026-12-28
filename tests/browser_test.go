package tests

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/require"
	"orus.io/orus-io/go-orusapi/testutils"

	"github.com/neper-stars/neper/lib/notify"
)

// TestNotificationsOfABrowser connects as a page does: without the header Authorization
func TestNotificationsOfABrowser(t *testing.T) {
	log := testutils.GetLogger(t)
	configUpdater := NewAPITesterConfigUpdater(t, &log, true)
	tester := NewAPITester(t, configUpdater.UpdateConfig)
	defer tester.Close()
	tester.LoadFixtureFile("fixtures/merry_nosession.json")
	server := tester.TestServer()
	defer server.Close()

	var token string
	require.Equal(t, http.StatusOK, tester.MustPostJSON("/api/v1/auth/authenticate", JSONObj{
		"nickname": "Merry",
		"apikey":   "apikeyMerry",
	}, &token))

	connect := func(path, origin string, protocols ...string) (*websocket.Conn, *http.Response, error) {
		dialer := websocket.Dialer{Subprotocols: protocols, HandshakeTimeout: 10 * time.Second}
		return dialer.Dial("ws"+strings.TrimPrefix(server.URL, "http")+path, http.Header{"Origin": {origin}})
	}
	const notifications = "/api/v1/notifications"

	connection, response, err := connect(notifications, server.URL, "neper", "neper.bearer."+token)
	require.NoError(t, err)
	defer func() { _ = connection.Close() }()
	require.Equal(t, "neper", response.Header.Get("Sec-WebSocket-Protocol"), "the token does not come back")

	tester.SetHeader("Authorization", "Bearer "+token)
	require.Equal(t, http.StatusCreated, tester.MustPostJSON("/api/v1/sessions", JSONObj{"name": "Ring"}, nil))
	var change notify.ResourceChange
	require.NoError(t, connection.SetReadDeadline(time.Now().Add(10*time.Second)))
	require.NoError(t, connection.ReadJSON(&change))
	require.Equal(t, notify.ResourceChangeTypeSession, *change.Type)

	for name, refused := range map[string]struct {
		path, origin string
		protocols    []string
		status       int
	}{
		"no token":           {notifications, server.URL, []string{"neper"}, http.StatusUnauthorized},
		"wrong token":        {notifications, server.URL, []string{"neper", "neper.bearer.wrong"}, http.StatusUnauthorized},
		"page of other site": {notifications, "https://mordor.test", []string{"neper", "neper.bearer." + token}, http.StatusForbidden},
		"another path":       {"/api/v1/sessions", server.URL, []string{"neper", "neper.bearer." + token}, http.StatusUnauthorized},
	} {
		_, response, err := connect(refused.path, refused.origin, refused.protocols...)
		require.Error(t, err, name)
		require.NotNil(t, response, name)
		require.Equal(t, refused.status, response.StatusCode, name)
	}
}

func TestRootLeadsToTheLobby(t *testing.T) {
	log := testutils.GetLogger(t)
	tester := NewAPITester(t, NewAPITesterConfigUpdater(t, &log, true).UpdateConfig)
	defer tester.Close()
	server := tester.TestServer()
	defer server.Close()

	client := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, err := client.Get(server.URL + "/")
	require.NoError(t, err)
	defer func() { _ = response.Body.Close() }()
	require.Equal(t, http.StatusFound, response.StatusCode)
	require.Equal(t, "/play/lobby/", response.Header.Get("Location"))
}
