package handlers

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"

	sq "github.com/Masterminds/squirrel"
	"github.com/go-openapi/runtime/middleware"
	"github.com/jmoiron/sqlx"
	"github.com/rs/zerolog"
	"orus.io/orus-io/go-orusapi/database"

	errs "github.com/neper-stars/neper/lib/errors"
	"github.com/neper-stars/neper/models"
	"github.com/neper-stars/neper/restapi/operations"
)

// NewTurnFailureGetHandler creates a new handler for getting the reasons of a turn failure
func NewTurnFailureGetHandler(db *sqlx.DB) *TurnFailureGetHandler {
	return &TurnFailureGetHandler{db: db}
}

// TurnFailureGetHandler handles GET /sessions/{session_id}/turn/{year}/failure
// This endpoint is restricted to session managers and global managers only.
type TurnFailureGetHandler struct {
	db *sqlx.DB
}

// getTurnFailure returns the last failure of a year, or of the current turn when year is nil
func getTurnFailure(
	ctx context.Context, db *sqlx.DB, sessionID string, year *int64, principal *models.Principal,
) (*models.TurnFailure, error) {
	log := *zerolog.Ctx(ctx)
	tx, err := database.Begin(ctx, db)
	if err != nil {
		return nil, err
	}
	defer tx.RollbackIfOpened(log)
	sqlH := database.NewSQLHelper(ctx, tx, log)

	// ** Authorization - managers only **
	if !principal.IsGlobalManager {
		authorized, err := IsSessionManager(sqlH, principal.Subject, sessionID)
		if err != nil {
			return nil, err
		}
		if !authorized {
			return nil, errs.ErrForbidden
		}
	}

	if year == nil {
		var sessionFiles models.SessionFilesDB
		if err := sqlH.Get(&sessionFiles, lastSessionFilesQuery(sessionID)); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil, errs.NewErrSomethingNotFound("no session files found for session: " + sessionID)
			}
			return nil, err
		}
		year = &sessionFiles.Year
	}

	var failure models.TurnFailureDB
	if err := sqlH.GetWhere(&failure, sq.Eq{
		models.TurnFailureDBSessionIDColumn: sessionID,
		models.TurnFailureDBYearColumn:      *year,
	}); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, errs.NewErrSomethingNotFound(fmt.Sprintf("no failure for year %d", *year))
		}
		return nil, err
	}
	return &failure.TurnFailure, nil
}

// Handle handles the request
func (h *TurnFailureGetHandler) Handle(
	params operations.TurnFailureGetParams, principal *models.Principal,
) middleware.Responder {
	failure, err := getTurnFailure(params.HTTPRequest.Context(), h.db, params.SessionID, &params.Year, principal)
	if err != nil {
		switch {
		case errors.Is(err, errs.ErrForbidden):
			return operations.NewTurnFailureGetForbidden().WithPayload(&models.Error{
				Code:    http.StatusForbidden,
				Message: &verbotten,
			})
		case errors.Is(err, errs.ErrNotFound):
			return operations.NewTurnFailureGetNotFound().WithPayload(models.FromError(err))
		default:
			return InternalError(err, zerolog.Ctx(params.HTTPRequest.Context()), false)
		}
	}
	return operations.NewTurnFailureGetOK().WithPayload(failure)
}

// NewTurnLatestFailureGetHandler creates a new handler for getting why the current turn is blocked
func NewTurnLatestFailureGetHandler(db *sqlx.DB) *TurnLatestFailureGetHandler {
	return &TurnLatestFailureGetHandler{db: db}
}

// TurnLatestFailureGetHandler handles GET /sessions/{session_id}/turn/latest/failure
// This endpoint is restricted to session managers and global managers only.
type TurnLatestFailureGetHandler struct {
	db *sqlx.DB
}

// Handle handles the request
func (h *TurnLatestFailureGetHandler) Handle(
	params operations.TurnLatestFailureGetParams, principal *models.Principal,
) middleware.Responder {
	failure, err := getTurnFailure(params.HTTPRequest.Context(), h.db, params.SessionID, nil, principal)
	if err != nil {
		switch {
		case errors.Is(err, errs.ErrForbidden):
			return operations.NewTurnLatestFailureGetForbidden().WithPayload(&models.Error{
				Code:    http.StatusForbidden,
				Message: &verbotten,
			})
		case errors.Is(err, errs.ErrNotFound):
			return operations.NewTurnLatestFailureGetNotFound().WithPayload(models.FromError(err))
		default:
			return InternalError(err, zerolog.Ctx(params.HTTPRequest.Context()), false)
		}
	}
	return operations.NewTurnLatestFailureGetOK().WithPayload(failure)
}
