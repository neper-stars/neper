package handlers

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"time"

	sq "github.com/Masterminds/squirrel"
	"github.com/go-openapi/runtime/middleware"
	"github.com/jmoiron/sqlx"
	"github.com/rs/zerolog"
	"orus.io/orus-io/go-orusapi/database"

	"github.com/neper-stars/neper/lib/deadline"
	errs "github.com/neper-stars/neper/lib/errors"
	"github.com/neper-stars/neper/lib/notify"
	"github.com/neper-stars/neper/lib/sessionSubmitter"
	"github.com/neper-stars/neper/models"
	"github.com/neper-stars/neper/models/types"
	"github.com/neper-stars/neper/restapi/operations"
)

// NewTurnUnblockHandler creates a new handler for unblocking a turn that could not be generated
func NewTurnUnblockHandler(db *sqlx.DB, submitter sessionSubmitter.SessionSubmitter, notifyService notify.NotifyService) *TurnUnblockHandler {
	return &TurnUnblockHandler{db: db, submitter: submitter, notifyService: notifyService}
}

// TurnUnblockHandler handles POST /sessions/{session_id}/turn/{year}/unblock
// This endpoint is restricted to session managers and global managers only.
type TurnUnblockHandler struct {
	db            *sqlx.DB
	submitter     sessionSubmitter.SessionSubmitter
	notifyService notify.NotifyService
}

func (h *TurnUnblockHandler) handle(
	ctx context.Context, params operations.TurnUnblockParams, principal *models.Principal,
) error {
	log := zerolog.Ctx(ctx).With().
		Str("handler", "TurnUnblockHandler").
		Str("sessionID", params.SessionID).
		Int64("year", params.Year).
		Logger()
	tx, err := database.Begin(ctx, h.db)
	if err != nil {
		return err
	}
	defer tx.RollbackIfOpened(log)
	sqlH := database.NewSQLHelper(ctx, tx, log)

	// ** Authorization - managers only **
	if !principal.IsGlobalManager {
		authorized, err := IsSessionManager(sqlH, principal.Subject, params.SessionID)
		if err != nil {
			return err
		}
		if !authorized {
			return errs.ErrForbidden
		}
	}

	if err := checkNotArchived(sqlH, params.SessionID); err != nil {
		return err
	}

	var sessionFiles models.SessionFilesDB
	if err := sqlH.Get(&sessionFiles, lockLastSessionFilesQuery(params.SessionID)); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return errs.NewErrPreconditionFailed("game not started: no session files found for session")
		}
		return err
	}
	if sessionFiles.Year != params.Year {
		return errs.NewErrPreconditionFailed(fmt.Sprintf("the current turn is %d", sessionFiles.Year))
	}

	// Without a failure the turn is waiting for players or being generated: orders must not
	// change. Removing it makes sure that a turn is not generated twice when several
	// managers do this at the same time.
	res, err := sqlH.Exec(database.SQ.Delete(models.TurnFailureDBTable).Where(sq.Eq{
		models.TurnFailureDBSessionIDColumn: params.SessionID,
		models.TurnFailureDBYearColumn:      params.Year,
	}))
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return errs.NewErrPreconditionFailed("this turn is not blocked")
	}

	for _, playerOrder := range params.UnblockRequest.DiscardOrders {
		if playerOrder < 0 || playerOrder >= int64(len(sessionFiles.Orders)) {
			return errs.NewErrInvalidSomething(fmt.Sprintf("there is no player %d", playerOrder))
		}
		sessionFiles.Orders[playerOrder] = types.Order{}
	}
	if err := sqlH.UpdateColumns(&sessionFiles, models.SessionFilesDBOrdersColumn); err != nil {
		return err
	}
	// Those who have to play again get all their time
	if len(params.UnblockRequest.DiscardOrders) > 0 {
		if err := deadline.Start(sqlH, params.SessionID, params.Year, time.Now()); err != nil {
			return err
		}
	}
	var players []models.SessionPlayerRaceDB
	if err := sqlH.Select(&players, sessionPlayerRaceForSessionQuery(params.SessionID)); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	log.Info().Ints64("discardedOrders", params.UnblockRequest.DiscardOrders).Msg("turn unblocked by a manager")

	if h.notifyService != nil {
		_ = h.notifyService.PublishTurnUnblocked(params.SessionID, params.Year)
		_ = h.notifyService.PublishOrderStatusUpdate(params.SessionID, params.Year)
	}
	if allOrdersSubmitted(sessionFiles, players) {
		if err := h.submitter.Sub(params.SessionID, params.Year); err != nil {
			log.Err(err).Msg("failed to signal the turn generator, our session is ready")
			return err
		}
	}
	return nil
}

// Handle handles the request
func (h *TurnUnblockHandler) Handle(
	params operations.TurnUnblockParams, principal *models.Principal,
) middleware.Responder {
	if err := h.handle(params.HTTPRequest.Context(), params, principal); err != nil {
		switch {
		case errors.Is(err, errs.ErrForbidden):
			return operations.NewTurnUnblockForbidden().WithPayload(&models.Error{
				Code:    http.StatusForbidden,
				Message: &verbotten,
			})
		case errors.Is(err, errs.ErrPreconditionFailed):
			return operations.NewTurnUnblockPreconditionFailed().WithPayload(models.FromError(err))
		case errors.Is(err, errs.ErrInvalid):
			return BadRequest(err.Error(), zerolog.Ctx(params.HTTPRequest.Context()))
		default:
			return InternalError(err, zerolog.Ctx(params.HTTPRequest.Context()), false)
		}
	}
	return operations.NewTurnUnblockNoContent()
}
