package handlers

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"time"

	"github.com/go-openapi/runtime/middleware"
	"github.com/jmoiron/sqlx"
	"github.com/rs/zerolog"
	"orus.io/orus-io/go-orusapi/database"

	"github.com/neper-stars/neper/lib/deadline"
	errs "github.com/neper-stars/neper/lib/errors"
	"github.com/neper-stars/neper/lib/notify"
	"github.com/neper-stars/neper/models"
	"github.com/neper-stars/neper/restapi/operations"
)

// TurnDeadlineHandler lets managers choose the time that players have for each turn
type TurnDeadlineHandler struct {
	db            *sqlx.DB
	notifyService notify.NotifyService
	now           func() time.Time
}

// NewTurnDeadlineHandler ...
func NewTurnDeadlineHandler(db *sqlx.DB, notifyService notify.NotifyService, now func() time.Time) *TurnDeadlineHandler {
	return &TurnDeadlineHandler{db: db, notifyService: notifyService, now: now}
}

// change runs in a transaction what a manager wants to do with the deadline
func (h *TurnDeadlineHandler) change(
	ctx context.Context, sessionID string, principal *models.Principal, do func(database.SQLHelper) error,
) error {
	log := *zerolog.Ctx(ctx)
	tx, err := database.Begin(ctx, h.db)
	if err != nil {
		return err
	}
	defer tx.RollbackIfOpened(log)
	sqlH := database.NewSQLHelper(ctx, tx, log)

	authorized := principal.IsGlobalManager
	if !authorized {
		if authorized, err = IsSessionManager(sqlH, principal.Subject, sessionID); err != nil {
			return err
		}
	}
	if !authorized {
		return errs.ErrForbidden
	}
	if err := checkNotArchived(sqlH, sessionID); err != nil {
		return err
	}
	if err := do(sqlH); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if h.notifyService != nil {
		_ = h.notifyService.PublishSessionUpdate(sessionID)
	}
	return nil
}

func (h *TurnDeadlineHandler) set(
	ctx context.Context, sessionID string, wanted *models.TurnDeadline, principal *models.Principal,
) (*models.TurnDeadline, error) {
	chosen := models.TurnDeadlineDB{SessionID: sessionID, Minutes: wanted.Minutes, ReplaceMissing: wanted.ReplaceMissing}
	err := h.change(ctx, sessionID, principal, func(sqlH database.SQLHelper) error {
		// The players of a started game have all this time from now
		var files models.SessionFilesDB
		started := true
		if err := sqlH.Get(&files, lockLastSessionFilesQuery(sessionID)); errors.Is(err, sql.ErrNoRows) {
			started = false
		} else if err != nil {
			return err
		}
		if err := sqlH.Upsert(&chosen); err != nil {
			return err
		}
		if !started {
			return nil
		}
		if err := deadline.Start(sqlH, sessionID, files.Year, h.now()); err != nil {
			return err
		}
		return sqlH.GetByPKey(&chosen, sessionID)
	})
	if err != nil {
		return nil, err
	}
	return chosen.API(), nil
}

func (h *TurnDeadlineHandler) remove(ctx context.Context, sessionID string, principal *models.Principal) error {
	return h.change(ctx, sessionID, principal, func(sqlH database.SQLHelper) error {
		_, err := sqlH.Exec(database.SQ.
			Delete(models.TurnDeadlineDBTable).
			Where(models.TurnDeadlineDBSessionIDColumn+" = ?", sessionID))
		return err
	})
}

func (h *TurnDeadlineHandler) refuse(ctx context.Context, err error) middleware.Responder {
	log := zerolog.Ctx(ctx)
	switch {
	case errors.Is(err, errs.ErrForbidden):
		return &ErrorResponder{code: http.StatusForbidden, err: &models.Error{Code: http.StatusForbidden, Message: &verbotten}}
	case errors.Is(err, errs.ErrNotFound):
		return NotFound(err.Error(), log)
	case errors.Is(err, errs.ErrPreconditionFailed):
		return PreconditionFailed(err.Error(), log)
	default:
		return InternalError(err, log, false)
	}
}

// Set handles PUT /sessions/{session_id}/deadline
func (h *TurnDeadlineHandler) Set(params operations.TurnDeadlineSetParams, principal *models.Principal) middleware.Responder {
	ctx := params.HTTPRequest.Context()
	chosen, err := h.set(ctx, params.SessionID, params.Deadline, principal)
	if err != nil {
		return h.refuse(ctx, err)
	}
	return operations.NewTurnDeadlineSetOK().WithPayload(chosen)
}

// Delete handles DELETE /sessions/{session_id}/deadline
func (h *TurnDeadlineHandler) Delete(params operations.TurnDeadlineDeleteParams, principal *models.Principal) middleware.Responder {
	ctx := params.HTTPRequest.Context()
	if err := h.remove(ctx, params.SessionID, principal); err != nil {
		return h.refuse(ctx, err)
	}
	return operations.NewTurnDeadlineDeleteNoContent()
}
