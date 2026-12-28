package handlers

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"orus.io/orus-io/go-orusapi/database"
	"orus.io/orus-io/go-orusapi/testutils"

	"github.com/neper-stars/neper/auth"
	"github.com/neper-stars/neper/fixtures"
	"github.com/neper-stars/neper/migration"
	"github.com/neper-stars/neper/models"
	"github.com/neper-stars/neper/sync"
)

func TestNotificationsFollowTheRights(t *testing.T) {
	log := testutils.GetLogger(t)
	ctx := log.WithContext(context.Background())
	testdb := database.GetTestDB(ctx, t, migration.Source)
	defer testdb.Close()
	authSource := auth.NewAuth(auth.TokenOptions{Secret: "74657374", Expiration: 5 * time.Minute}, testdb.DB, time.Now, log)
	defer authSource.Close()
	syncWorker, err := sync.NewWorker(testdb.DB, log)
	require.NoError(t, err)
	fixtures.LoadFixtureFile(t, syncWorker, "fixtures/merry_nosession.json")
	set := func(change string) {
		_, err := testdb.Exec("UPDATE user_profile SET " + change + " WHERE id = 'merryID'")
		require.NoError(t, err)
	}

	set("is_manager = true")
	merry, err := authSource.Authenticate(ctx, &models.Credentials{Nickname: "Merry", Apikey: "apikeyMerry"})
	require.NoError(t, err)
	responder := NotificationsResponder{auth: authSource, principal: merry, logger: &log}
	require.True(t, responder.stillSignedIn(ctx))
	require.True(t, responder.principal.IsGlobalManager)

	set("is_manager = false")
	require.True(t, responder.stillSignedIn(ctx))
	require.False(t, responder.principal.IsGlobalManager)

	set(models.UserProfileDBAPIKeyColumn + " = 'another'")
	require.False(t, responder.stillSignedIn(ctx))
}
