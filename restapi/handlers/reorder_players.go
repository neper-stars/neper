package handlers

import (
	"context"
	"database/sql"
	"errors"
	"net/http"

	"github.com/go-openapi/runtime/middleware"
	"github.com/jmoiron/sqlx"
	"github.com/rs/zerolog"
	"orus.io/orus-io/go-orusapi/database"

	errs "github.com/neper-stars/neper/lib/errors"
	"github.com/neper-stars/neper/lib/notify"
	"github.com/neper-stars/neper/models"
	"github.com/neper-stars/neper/restapi/operations"
)

// NewReorderPlayersHandler ...
func NewReorderPlayersHandler(log *zerolog.Logger, db *sqlx.DB, notifyService *notify.Service) *ReorderPlayersHandler {
	return &ReorderPlayersHandler{db: db, log: log, notifyService: notifyService}
}

// ReorderPlayersHandler handles /circles
type ReorderPlayersHandler struct {
	db            *sqlx.DB
	log           *zerolog.Logger
	notifyService *notify.Service
}

func (h *ReorderPlayersHandler) handle(
	ctx context.Context, params operations.ReorderPlayersParams, principal *models.Principal,
) ([]*models.PlayerOrder, error) {
	authorized, err := h.Authorize(ctx, params, principal)
	if err != nil {
		return nil, err
	}
	if !authorized {
		return nil, errs.ErrForbidden
	}
	players := params.Players

	// Validate player orders are 0-indexed with no gaps
	if err := ValidatePlayerOrder(players); err != nil {
		return nil, err
	}

	log := *zerolog.Ctx(ctx)
	tx, err := database.Begin(ctx, h.db)
	if err != nil {
		return nil, err
	}
	defer tx.RollbackIfOpened(log)
	sqlH := database.NewSQLHelper(ctx, tx, log)

	// Lock the session, so that its game cannot start with the old order
	var sessionDB models.SessionDB
	if err := sqlH.GetByPKeyForUpdate(&sessionDB, params.SessionID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, errs.NewErrSessionNotFound("session not found: " + params.SessionID)
		}
		return nil, err
	}
	// The order gives each player their turns: it cannot change once the game exists
	if sessionDB.State != models.SessionStatePending {
		return nil, errs.NewErrInvalidSomething("the players can only be reordered before the game starts")
	}

	sessionPlayerRaces, err := sessionDB.SessionPlayerRaces(&sqlH)
	if err != nil {
		return nil, err
	}
	reordered, err := placePlayers(sessionPlayerRaces, players)
	if err != nil {
		return nil, err
	}
	if _, err := NormalizePlayerOrders(&sqlH, params.SessionID, reordered); err != nil {
		h.log.Err(err).Str("sessionID", params.SessionID).Msg("failed to reorder the players")
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}

	// Publish notification after successful commit
	if h.notifyService != nil {
		_ = h.notifyService.PublishSessionUpdate(params.SessionID)
	}

	return params.Players, nil
}

// placePlayers returns the players of a session in the requested order, which must have
// all of them and nobody else. All bots have the same user, so the request cannot tell
// them apart: they keep their order among them.
func placePlayers(current []models.SessionPlayerRace, requested []*models.PlayerOrder) ([]models.SessionPlayerRace, error) {
	if len(requested) != len(current) {
		return nil, errs.NewErrInvalidSomething("the order must have all the players of the session")
	}
	byUser := make(map[string][]models.SessionPlayerRace)
	for _, player := range current {
		byUser[player.UserProfileID] = append(byUser[player.UserProfileID], player)
	}
	users := make([]string, len(requested))
	for _, player := range requested {
		users[player.PlayerOrder] = player.UserProfileID
	}
	placed := make([]models.SessionPlayerRace, 0, len(users))
	for _, user := range users {
		if len(byUser[user]) == 0 {
			return nil, errs.NewErrInvalidSomething("the order must have each player of the session once")
		}
		placed = append(placed, byUser[user][0])
		byUser[user] = byUser[user][1:]
	}
	return placed, nil
}

// Handle handles the request
func (h *ReorderPlayersHandler) Handle(
	params operations.ReorderPlayersParams, principal *models.Principal,
) middleware.Responder {
	session, err := h.handle(params.HTTPRequest.Context(), params, principal)
	if err != nil {
		switch {
		case errors.Is(err, errs.ErrForbidden):
			return operations.NewReorderPlayersForbidden().WithPayload(&models.Error{
				Code:    http.StatusForbidden,
				Message: &verbotten,
			})
		case errors.Is(err, errs.ErrNotFound):
			return NotFound(err.Error(), zerolog.Ctx(params.HTTPRequest.Context()))
		case errors.Is(err, errs.ErrInvalid):
			return BadRequest(err.Error(), zerolog.Ctx(params.HTTPRequest.Context()))
		default:
			return InternalError(err, zerolog.Ctx(params.HTTPRequest.Context()), false)
		}
	}
	return operations.NewReorderPlayersOK().WithPayload(session)
}

func (h *ReorderPlayersHandler) Authorize(
	ctx context.Context, params operations.ReorderPlayersParams, principal *models.Principal,
) (bool, error) {
	// Pending users cannot reorder players
	if principal.IsPending {
		return false, nil
	}
	if principal.IsGlobalManager {
		return true, nil
	}
	var authRes models.UserProfileSessionRelDB
	query := userProfileSessionRelationQuery(principal.Subject, params.SessionID)
	if err := database.GetContext(ctx, h.db, &authRes, query, h.log); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			h.log.Debug().Msg("auth: no matching userprofile session relation --> reject")
			return false, nil
		}
		return false, err
	}
	return authRes.IsManager, nil
}
