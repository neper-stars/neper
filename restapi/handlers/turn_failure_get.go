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

func (h *TurnFailureGetHandler) handle(
	ctx context.Context, params operations.TurnFailureGetParams, principal *models.Principal,
) (*models.TurnFailure, error) {
	log := *zerolog.Ctx(ctx)
	tx, err := database.Begin(ctx, h.db)
	if err != nil {
		return nil, err
	}
	defer tx.RollbackIfOpened(log)
	sqlH := database.NewSQLHelper(ctx, tx, log)

	// ** Authorization - managers only **
	if !principal.IsGlobalManager {
		authorized, err := IsSessionManager(sqlH, principal.Subject, params.SessionID)
		if err != nil {
			return nil, err
		}
		if !authorized {
			return nil, errs.ErrForbidden
		}
	}

	var failure models.TurnFailureDB
	if err := sqlH.GetWhere(&failure, sq.Eq{
		models.TurnFailureDBSessionIDColumn: params.SessionID,
		models.TurnFailureDBYearColumn:      params.Year,
	}); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, errs.NewErrSomethingNotFound(fmt.Sprintf("no failure for year %d", params.Year))
		}
		return nil, err
	}
	return &failure.TurnFailure, nil
}

// Handle handles the request
func (h *TurnFailureGetHandler) Handle(
	params operations.TurnFailureGetParams, principal *models.Principal,
) middleware.Responder {
	failure, err := h.handle(params.HTTPRequest.Context(), params, principal)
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
