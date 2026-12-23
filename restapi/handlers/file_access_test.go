package handlers

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/go-openapi/strfmt"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/dgrijalva/jwt-go.v3"
	"orus.io/orus-io/go-orusapi/database"
	"orus.io/orus-io/go-orusapi/testutils"

	"github.com/neper-stars/neper/fixtures"
	errs "github.com/neper-stars/neper/lib/errors"
	"github.com/neper-stars/neper/lib/notify"
	"github.com/neper-stars/neper/migration"
	"github.com/neper-stars/neper/models"
	"github.com/neper-stars/neper/restapi/operations"
	"github.com/neper-stars/neper/sync"
)

// brokenNotifyService cannot reach anyone
type brokenNotifyService struct{ *notify.TestNotifyService }

func (brokenNotifyService) PublishFileAccess(string, notify.FileAccessMeta) error {
	return errors.New("no connection")
}

func TestFileAccess(t *testing.T) {
	log := testutils.GetLogger(t)
	ctx := log.WithContext(context.Background())
	testdb := database.GetTestDB(ctx, t, migration.Source)
	defer testdb.Close()

	syncWorker, err := sync.NewWorker(testdb.DB, log)
	require.NoError(t, err)
	// merry (player 0) is the manager of the session, gollum is player 1
	fixtures.LoadFixtureFile(t, syncWorker, "fixtures/merryvsgollum.json")
	fixtures.LoadFixtureFile(t, syncWorker, "fixtures/merryvsgollum_turn0_files.json")
	fixtures.LoadFixtureFile(t, syncWorker, "fixtures/merryvsgollum_started.json")

	const sessionID = "merryvsgollumID"
	principal := func(userID string, global bool) *models.Principal {
		return &models.Principal{IsGlobalManager: global, StandardClaims: jwt.StandardClaims{
			Subject: userID, ExpiresAt: time.Now().Add(time.Minute).Unix(),
		}}
	}
	merry, gollum := principal("merryID", false), principal("gollumID", false)
	outsider, admin := principal("sauronID", false), principal("adminID", true)

	notifications := notify.NewTestNotifyService(&log)
	files := func(service notify.NotifyService, who *models.Principal) error {
		_, err := NewSessionFilesGetHandler(&log, testdb.DB, service).
			handle(ctx, operations.SessionFilesGetParams{SessionID: sessionID}, who)
		return err
	}
	history := func(who *models.Principal) error {
		_, err := NewHistoricBackupHandler(&log, testdb.DB, notifications).
			handle(ctx, operations.HistoricBackupParams{SessionID: sessionID}, who)
		return err
	}
	list := func(who *models.Principal) ([]*models.FileAccess, error) {
		return NewFileAccessesListHandler(testdb.DB).
			handle(ctx, operations.FileAccessesListParams{SessionID: sessionID}, who)
	}
	reset := func() {
		notifications.Clear()
		_, err := testdb.Exec("DELETE FROM file_access")
		require.NoError(t, err)
	}
	nobodyInformed := func(t *testing.T) {
		t.Helper()
		assert.Empty(t, notifications.Messages)
		accesses, err := list(gollum)
		require.NoError(t, err)
		assert.Empty(t, accesses)
	}

	t.Run("players_are_informed", func(t *testing.T) {
		reset()
		require.NoError(t, files(notifications, merry))
		require.Len(t, notifications.Messages, 1)
		change := notifications.Messages[0]
		assert.Equal(t, notify.ResourceChangeTypeFileAccess, *change.Type)
		assert.Equal(t, notify.ResourceChangeActionCreated, *change.Action)
		assert.Equal(t, sessionID, *change.ID)

		accesses, err := list(gollum)
		require.NoError(t, err)
		require.Len(t, accesses, 1)
		access := accesses[0]
		assert.Equal(t, "merryID", access.UserProfileID)
		assert.NotEmpty(t, access.Nickname)
		assert.NotEqual(t, "merryID", access.Nickname)
		assert.EqualValues(t, 2400, access.Year)
		assert.False(t, access.AllYears)
		assert.WithinDuration(t, time.Now(), time.Time(access.CreatedAt), time.Minute)
		assert.Equal(t, notify.FileAccessMeta{
			UserProfileID: "merryID", Nickname: access.Nickname, Year: 2400,
		}, change.Metadata)
	})

	t.Run("complete_history", func(t *testing.T) {
		reset()
		require.NoError(t, files(notifications, merry))
		require.NoError(t, history(admin))
		assert.Len(t, notifications.Messages, 2)
		accesses, err := list(gollum)
		require.NoError(t, err)
		require.Len(t, accesses, 2)
		assert.Equal(t, "adminID", accesses[0].UserProfileID, "the last one is first")
		assert.True(t, accesses[0].AllYears)
	})

	t.Run("own_history_is_not_a_secret", func(t *testing.T) {
		reset()
		require.NoError(t, history(merry))
		require.NoError(t, history(gollum))
		nobodyInformed(t)
	})

	t.Run("refused_download", func(t *testing.T) {
		reset()
		require.ErrorIs(t, files(notifications, gollum), errs.ErrForbidden)
		nobodyInformed(t)
	})

	t.Run("still_listed_when_the_notification_fails", func(t *testing.T) {
		reset()
		require.NoError(t, files(brokenNotifyService{notifications}, merry))
		accesses, err := list(gollum)
		require.NoError(t, err)
		assert.Len(t, accesses, 1)
	})

	t.Run("members_only", func(t *testing.T) {
		_, err := list(outsider)
		require.ErrorIs(t, err, errs.ErrForbidden)
		_, err = list(admin)
		require.NoError(t, err)

		resource, id, action := notify.ResourceChangeTypeFileAccess, sessionID, notify.ResourceChangeActionCreated
		for who, expected := range map[*models.Principal]bool{merry: true, gollum: true, outsider: false, admin: true} {
			responder := &NotificationsResponder{db: testdb.DB, logger: &log, principal: who}
			ok, err := responder.canAccess(ctx, &notify.ResourceChange{Type: &resource, ID: &id, Action: &action})
			require.NoError(t, err)
			assert.Equal(t, expected, ok, who.Subject)
		}
	})

	t.Run("nothing_to_hide_when_archived", func(t *testing.T) {
		reset()
		_, err := testdb.Exec("UPDATE session SET state = $1 WHERE id = $2", models.SessionStateArchived, sessionID)
		require.NoError(t, err)
		require.NoError(t, files(notifications, merry))
		require.NoError(t, history(admin))
		nobodyInformed(t)
	})
}

func TestTurnLatestFailure(t *testing.T) {
	log := testutils.GetLogger(t)
	ctx := log.WithContext(context.Background())
	testdb := database.GetTestDB(ctx, t, migration.Source)
	defer testdb.Close()

	syncWorker, err := sync.NewWorker(testdb.DB, log)
	require.NoError(t, err)
	fixtures.LoadFixtureFile(t, syncWorker, "fixtures/merryvsgollum.json")
	fixtures.LoadFixtureFile(t, syncWorker, "fixtures/merryvsgollum_turn0_files.json")

	const sessionID = "merryvsgollumID"
	latest := func(userID string) (*models.TurnFailure, error) {
		return getTurnFailure(ctx, testdb.DB, sessionID, nil, &models.Principal{StandardClaims: jwt.StandardClaims{Subject: userID}})
	}
	sqlH := database.NewSQLHelper(ctx, testdb.DB, log)
	insert := func(id string, year int64) {
		_, err := sqlH.Insert(&models.TurnFailureDB{TurnFailure: models.TurnFailure{
			ID: id, SessionID: sessionID, Year: year, CreatedAt: strfmt.DateTime(time.Now()),
		}})
		require.NoError(t, err)
	}

	insert("oldID", 2399)
	_, err = latest("merryID")
	require.ErrorIs(t, err, errs.ErrNotFound, "only the current turn matters")

	insert("currentID", 2400)
	failure, err := latest("merryID")
	require.NoError(t, err)
	assert.Equal(t, "currentID", failure.ID)

	_, err = latest("gollumID")
	require.ErrorIs(t, err, errs.ErrForbidden)
}
