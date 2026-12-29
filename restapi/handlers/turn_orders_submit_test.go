package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/neper-stars/houston/blocks"
	"github.com/neper-stars/houston/parser"
	"github.com/neper-stars/stars-modernclient/engine/game"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/dgrijalva/jwt-go.v3"
	"orus.io/orus-io/go-orusapi/database"
	"orus.io/orus-io/go-orusapi/testutils"

	"github.com/neper-stars/neper/fixtures"
	errs "github.com/neper-stars/neper/lib/errors"
	"github.com/neper-stars/neper/lib/sessionSubmitter"
	"github.com/neper-stars/neper/lib/stars"
	"github.com/neper-stars/neper/migration"
	"github.com/neper-stars/neper/models"
	"github.com/neper-stars/neper/restapi/operations"
	"github.com/neper-stars/neper/sync"
)

func TestSubmitOrdersAsJSON(t *testing.T) {
	log := testutils.GetLogger(t)
	ctx := log.WithContext(context.Background())
	testdb := database.GetTestDB(ctx, t, migration.Source)
	defer testdb.Close()
	syncWorker, err := sync.NewWorker(testdb.DB, log)
	require.NoError(t, err)
	// merry already gave orders for the year 2400, gollum did not
	fixtures.LoadFixtureFile(t, syncWorker, "fixtures/merryvsgollum.json")
	fixtures.LoadFixtureFile(t, syncWorker, "fixtures/merryvsgollum_turn0_files.json")

	const sessionID = "merryvsgollumID"
	turnSubmitter := sessionSubmitter.NewTestSessionSubmitter(&log)
	files := NewTurnSubmitHandler(&log, testdb.DB, turnSubmitter, nil)
	handler := NewTurnOrdersSubmitHandler(files)
	submit := func(t *testing.T, h *TurnOrdersSubmitHandler, user string, year int64, text string) (*TurnDetails, error) {
		t.Helper()
		var body any
		require.NoError(t, json.Unmarshal([]byte(text), &body))
		return h.handle(ctx, operations.TurnOrdersSubmitParams{SessionID: sessionID, Year: year, Submission: body},
			&models.Principal{StandardClaims: jwt.StandardClaims{Subject: user}})
	}
	write := func(t *testing.T, schema int, orders ...game.Order) string {
		t.Helper()
		text, err := json.Marshal(game.Submission{Schema: schema, Orders: orders})
		require.NoError(t, err)
		return string(text)
	}
	research := game.Order{Research: &game.Research{Percent: 21, Current: game.Biotechnology, Next: game.LowestField}}
	valid := write(t, game.Schema, research)

	for _, tt := range []struct {
		name, user, body string
		year             int64
		expected         error
		message          string
	}{
		{"not_a_player", "frodoID", valid, 2400, errs.ErrForbidden, ""},
		{"other_year", "gollumID", valid, 2401, errs.ErrInvalid, "2401"},
		{"other_schema", "gollumID", write(t, game.Schema+1, research), 2400, errs.ErrPreconditionFailed, "schema"},
		{"no_schema", "gollumID", `{"orders": []}`, 2400, errs.ErrPreconditionFailed, "schema"},
		{"not_a_submission", "gollumID", `[1, 2]`, 2400, errs.ErrInvalid, ""},
		{"unknown_field", "gollumID", fmt.Sprintf(`{"schema": %d, "orders": [], "draft": true}`, game.Schema), 2400, errs.ErrInvalid, "draft"},
		{"invalid_order", "gollumID", write(t, game.Schema, research, game.Order{Settings: &game.PlanetSettings{Planet: 5000}}), 2400, errs.ErrInvalid, "order 2"},
		{"twice", "merryID", valid, 2400, errs.ErrConflict, "already"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, err := submit(t, handler, tt.user, tt.year, tt.body)
			require.ErrorIs(t, err, tt.expected)
			assert.Contains(t, err.Error(), tt.message)
			assert.Empty(t, turnSubmitter.Msgs)
		})
	}

	t.Run("the_last_player_submits", func(t *testing.T) {
		details, err := submit(t, handler, "gollumID", 2400, valid)
		require.NoError(t, err)
		assert.Equal(t, &TurnDetails{SessionID: sessionID, Year: 2400, PlayerOrder: 1}, details)
		assert.Len(t, turnSubmitter.Msgs, 1)

		var stored models.SessionFilesDB
		require.NoError(t, testdb.Get(&stored, "SELECT orders FROM "+models.SessionFilesDBTable+" WHERE session_id = $1", sessionID))
		file, err := stars.B64Decode(stored.Orders[1].B64Data)
		require.NoError(t, err)
		list, err := parser.FileData(file).BlockList()
		require.NoError(t, err)
		require.Len(t, list, 4, "header, hash, research and footer")
		change, ok := list[2].(blocks.ResearchChangeBlock)
		require.True(t, ok)
		assert.Equal(t, 21, change.BudgetPercent)
	})

	t.Run("too_late_to_replace", func(t *testing.T) {
		var body any
		require.NoError(t, json.Unmarshal([]byte(valid), &body))
		replace := true
		_, err := handler.handle(ctx, operations.TurnOrdersSubmitParams{SessionID: sessionID, Year: 2400, Submission: body, Replace: &replace},
			&models.Principal{StandardClaims: jwt.StandardClaims{Subject: "gollumID"}})
		require.ErrorIs(t, err, errs.ErrPreconditionFailed, "the turn is being generated")
		assert.Len(t, turnSubmitter.Msgs, 1)
	})
}
