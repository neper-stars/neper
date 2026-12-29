package handlers

import (
	"context"
	"database/sql"
	"errors"
	"net/http"

	"github.com/go-openapi/runtime/middleware"
	"github.com/jmoiron/sqlx"
	"github.com/neper-stars/houston/store"
	"github.com/rs/zerolog"
	"orus.io/orus-io/go-orusapi/database"

	errs "github.com/neper-stars/neper/lib/errors"
	"github.com/neper-stars/neper/lib/notify"
	"github.com/neper-stars/neper/lib/sessionSubmitter"
	"github.com/neper-stars/neper/models"
	"github.com/neper-stars/neper/restapi/operations"
)

// NewSessionPlayerSwitchToAIHandler creates a new handler for switching a player to AI control
func NewSessionPlayerSwitchToAIHandler(log *zerolog.Logger, db *sqlx.DB, submitter sessionSubmitter.SessionSubmitter, notifyService notify.NotifyService) *SessionPlayerSwitchToAIHandler {
	return &SessionPlayerSwitchToAIHandler{db: db, log: log, submitter: submitter, notifyService: notifyService}
}

// SessionPlayerSwitchToAIHandler handles POST /sessions/{session_id}/player/{player_order}/switch_to_ai
type SessionPlayerSwitchToAIHandler struct {
	db            *sqlx.DB
	log           *zerolog.Logger
	submitter     sessionSubmitter.SessionSubmitter
	notifyService notify.NotifyService
}

func (h *SessionPlayerSwitchToAIHandler) handle(
	ctx context.Context, params operations.SessionPlayerSwitchToAIParams, principal *models.Principal,
) error {
	sessionID := params.SessionID
	playerOrder := int(params.PlayerOrder)

	log := *zerolog.Ctx(ctx)
	tx, err := database.Begin(ctx, h.db)
	if err != nil {
		return err
	}
	defer tx.RollbackIfOpened(log)
	sqlH := database.NewSQLHelper(ctx, tx, log)

	// ** Authorization - managers only **
	authorized, err := h.Authorize(sqlH, params, principal)
	if err != nil {
		return err
	}
	if !authorized {
		return errs.ErrForbidden
	}

	// The turn is generated if the others have submitted
	if err := checkNotArchived(sqlH, sessionID); err != nil {
		return err
	}

	// The lock makes sure that this change and the last orders, at the same time, both see each other
	var sessionFilesDB models.SessionFilesDB
	if err := sqlH.Get(&sessionFilesDB, lockLastSessionFilesQuery(sessionID)); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return errs.NewErrPreconditionFailed("game not started: no session files found for session")
		}
		return err
	}

	aiType, err := store.ParseAIExpertType(params.SwitchRequest.AiType)
	if err != nil {
		return errs.NewErrInvalidSomething("invalid AI type: " + err.Error())
	}
	aiTypeStr, err := playerToAI(sqlH, &sessionFilesDB, playerOrder, &aiType)
	if err != nil {
		return err
	}

	// Get session_player_race entries before commit to check readiness later
	var sessionPlayerRaces []models.SessionPlayerRaceDB
	query := sessionPlayerRaceForSessionQuery(sessionID)
	if err := sqlH.Select(&sessionPlayerRaces, query); err != nil {
		return err
	}

	if err := tx.Commit(); err != nil {
		return err
	}

	// Notify session managers about the player control change
	if h.notifyService != nil {
		_ = h.notifyService.PublishPlayerControlUpdate(sessionID, int64(playerOrder), &aiTypeStr)
	}

	// After switching a player to AI, check if all remaining human players have submitted
	// If so, trigger turn generation (similar to turn_submit.go logic)
	h.checkAndTriggerTurnGeneration(ctx, sessionID, sessionFilesDB, sessionPlayerRaces)

	return nil
}

// checkAndTriggerTurnGeneration checks if all remaining human players have submitted orders
// and triggers turn generation if they have
func (h *SessionPlayerSwitchToAIHandler) checkAndTriggerTurnGeneration(
	ctx context.Context, sessionID string, sessionFilesDB models.SessionFilesDB,
	sessionPlayerRaces []models.SessionPlayerRaceDB,
) {
	log := *zerolog.Ctx(ctx)

	// The player we just switched is already AI-controlled in sessionPlayerRaces
	if allOrdersSubmitted(sessionFilesDB, sessionPlayerRaces) {
		log.Info().
			Str("sessionID", sessionID).
			Int64("year", sessionFilesDB.Year).
			Msg("all remaining human players have submitted, triggering turn generation after AI switch")

		// Publish order status update notification
		if h.notifyService != nil {
			_ = h.notifyService.PublishOrderStatusUpdate(sessionID, sessionFilesDB.Year)
		}

		// Trigger turn generation
		if err := h.submitter.Sub(sessionID, sessionFilesDB.Year); err != nil {
			log.Err(err).Str("sessionID", sessionID).Msg("failed to signal turn generator after AI switch")
		}
	}
}

// Handle handles the request
func (h *SessionPlayerSwitchToAIHandler) Handle(
	params operations.SessionPlayerSwitchToAIParams, principal *models.Principal,
) middleware.Responder {
	err := h.handle(params.HTTPRequest.Context(), params, principal)
	if err != nil {
		switch {
		case errors.Is(err, errs.ErrForbidden):
			return operations.NewSessionPlayerSwitchToAIForbidden().WithPayload(&models.Error{
				Code:    http.StatusForbidden,
				Message: &verbotten,
			})
		case errors.Is(err, errs.ErrNotFound):
			return operations.NewSessionPlayerSwitchToAINotFound().WithPayload(models.FromError(err))
		case errors.Is(err, errs.ErrPreconditionFailed):
			return operations.NewSessionPlayerSwitchToAIPreconditionFailed().WithPayload(models.FromError(err))
		case errors.Is(err, errs.ErrInvalid):
			return BadRequest(err.Error(), zerolog.Ctx(params.HTTPRequest.Context()))
		default:
			return InternalError(err, zerolog.Ctx(params.HTTPRequest.Context()), false)
		}
	}
	return operations.NewSessionPlayerSwitchToAINoContent()
}

// Authorize checks if the user is a session manager or global manager
func (h *SessionPlayerSwitchToAIHandler) Authorize(
	sqlH database.SQLHelper, params operations.SessionPlayerSwitchToAIParams, principal *models.Principal,
) (bool, error) {
	if principal.IsGlobalManager {
		return true, nil
	}
	// Only session managers can switch players to AI
	return IsSessionManager(sqlH, principal.Subject, params.SessionID)
}
