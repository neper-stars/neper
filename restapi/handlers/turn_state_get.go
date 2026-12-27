package handlers

import (
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"

	sq "github.com/Masterminds/squirrel"
	"github.com/go-openapi/runtime/middleware"
	"github.com/jmoiron/sqlx"
	"github.com/neper-stars/stars-modernclient/engine/game"
	"github.com/neper-stars/stars-modernclient/engine/legacy"
	"github.com/rs/zerolog"
	"orus.io/orus-io/go-orusapi/database"

	errs "github.com/neper-stars/neper/lib/errors"
	"github.com/neper-stars/neper/models"
	"github.com/neper-stars/neper/restapi/operations"
)

// getTurnState returns what the user knows at a year, or at the latest turn when year is nil
func getTurnState(
	ctx context.Context, db *sqlx.DB, sessionID string, year *int64, principal *models.Principal,
) (*game.Turn, error) {
	playerOrder, years, err := getPlayedYears(ctx, db, sessionID, year, principal)
	if err != nil {
		return nil, err
	}

	// The player's own files only: those of the others are in the same rows
	var universe, turn []byte
	var earlier [][]byte
	for i, files := range years {
		if playerOrder < 0 || playerOrder >= int64(len(files.Turns)) {
			return nil, fmt.Errorf("session %s, year %d: no turn for player order %d", sessionID, files.Year, playerOrder)
		}
		file, err := base64.StdEncoding.DecodeString(files.Turns[playerOrder].B64Data)
		if err != nil {
			return nil, fmt.Errorf("session %s, year %d: turn: %w", sessionID, files.Year, err)
		}
		if i > 0 {
			earlier = append(earlier, file)
			continue
		}
		turn = file
		if universe, err = base64.StdEncoding.DecodeString(files.Universe); err != nil {
			return nil, fmt.Errorf("session %s, year %d: universe: %w", sessionID, files.Year, err)
		}
	}
	state, err := legacy.LoadAfter(universe, turn, earlier)
	if err != nil {
		return nil, fmt.Errorf("session %s, year %d: %w", sessionID, years[0].Year, err)
	}
	// Unlike the number that the game has in its files, it is never the same for two games
	state.ID = sessionID
	return state, nil
}

// getPlayedYears returns the player order of the user, and the files of the wanted year followed by those of the years before
func getPlayedYears(
	ctx context.Context, db *sqlx.DB, sessionID string, year *int64, principal *models.Principal,
) (int64, []models.SessionFilesDB, error) {
	log := *zerolog.Ctx(ctx)
	tx, err := database.Begin(ctx, db)
	if err != nil {
		return 0, nil, err
	}
	defer tx.RollbackIfOpened(log)
	sqlH := database.NewSQLHelper(ctx, tx, log)

	// ** Authorization - players only: a manager who does not play has no turn **
	isMember, err := IsSessionMember(sqlH, principal.Subject, sessionID)
	if err != nil {
		return 0, nil, err
	}
	if !isMember {
		return 0, nil, errs.ErrForbidden
	}
	var player models.SessionPlayerRaceDB
	if err := sqlH.Get(&player, sessionPlayerRaceQuery(principal.Subject, sessionID)); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 0, nil, errs.ErrForbidden
		}
		return 0, nil, err
	}

	where := sq.And{sq.Eq{models.SessionFilesDBSessionIDColumn: sessionID}}
	if year != nil {
		where = append(where, sq.LtOrEq{models.SessionFilesDBYearColumn: *year})
	}
	var years []models.SessionFilesDB
	if err := sqlH.Select(&years, database.SQ.
		Select(
			models.SessionFilesDBYearColumn,
			models.SessionFilesDBUniverseColumn,
			models.SessionFilesDBTurnsColumn,
		).
		From(models.SessionFilesDBTable).
		Where(where).
		OrderBy(models.SessionFilesDBYearColumn+" DESC"),
	); err != nil {
		return 0, nil, err
	}
	if len(years) == 0 || (year != nil && years[0].Year != *year) {
		return 0, nil, errs.NewErrSomethingNotFound("turn not found for session: " + sessionID)
	}
	return player.PlayerOrder, years, nil
}

// NewTurnStateGetHandler creates a new handler for getting a turn as JSON
func NewTurnStateGetHandler(db *sqlx.DB) *TurnStateGetHandler {
	return &TurnStateGetHandler{db: db}
}

// TurnStateGetHandler handles GET /sessions/{session_id}/turn/{year}/state
type TurnStateGetHandler struct {
	db *sqlx.DB
}

// Handle handles the request
func (h *TurnStateGetHandler) Handle(
	params operations.TurnStateGetParams, principal *models.Principal,
) middleware.Responder {
	state, err := getTurnState(params.HTTPRequest.Context(), h.db, params.SessionID, &params.Year, principal)
	if err != nil {
		switch {
		case errors.Is(err, errs.ErrForbidden):
			return operations.NewTurnStateGetForbidden().WithPayload(&models.Error{
				Code:    http.StatusForbidden,
				Message: &verbotten,
			})
		case errors.Is(err, errs.ErrNotFound):
			return operations.NewTurnStateGetNotFound().WithPayload(models.FromError(err))
		default:
			return InternalError(err, zerolog.Ctx(params.HTTPRequest.Context()), false)
		}
	}
	return operations.NewTurnStateGetOK().WithPayload(state)
}

// NewTurnLatestStateGetHandler creates a new handler for getting the latest turn as JSON
func NewTurnLatestStateGetHandler(db *sqlx.DB) *TurnLatestStateGetHandler {
	return &TurnLatestStateGetHandler{db: db}
}

// TurnLatestStateGetHandler handles GET /sessions/{session_id}/turn/latest/state
type TurnLatestStateGetHandler struct {
	db *sqlx.DB
}

// Handle handles the request
func (h *TurnLatestStateGetHandler) Handle(
	params operations.TurnLatestStateGetParams, principal *models.Principal,
) middleware.Responder {
	state, err := getTurnState(params.HTTPRequest.Context(), h.db, params.SessionID, nil, principal)
	if err != nil {
		switch {
		case errors.Is(err, errs.ErrForbidden):
			return operations.NewTurnLatestStateGetForbidden().WithPayload(&models.Error{
				Code:    http.StatusForbidden,
				Message: &verbotten,
			})
		case errors.Is(err, errs.ErrNotFound):
			return operations.NewTurnLatestStateGetNotFound().WithPayload(models.FromError(err))
		default:
			return InternalError(err, zerolog.Ctx(params.HTTPRequest.Context()), false)
		}
	}
	return operations.NewTurnLatestStateGetOK().WithPayload(state)
}
