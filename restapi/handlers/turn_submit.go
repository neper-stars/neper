package handlers

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"

	"github.com/go-openapi/runtime/middleware"
	"github.com/jmoiron/sqlx"
	hs "github.com/neper-stars/houston"
	"github.com/rs/zerolog"
	"orus.io/orus-io/go-orusapi/database"

	errs "github.com/neper-stars/neper/lib/errors"
	"github.com/neper-stars/neper/lib/notify"
	"github.com/neper-stars/neper/lib/sessionSubmitter"
	"github.com/neper-stars/neper/lib/stars"
	"github.com/neper-stars/neper/models"
	"github.com/neper-stars/neper/models/types"
	"github.com/neper-stars/neper/restapi/operations"
)

// NewTurnSubmitHandler ...
func NewTurnSubmitHandler(log *zerolog.Logger, db *sqlx.DB, submitter sessionSubmitter.SessionSubmitter, notifyService *notify.Service) *TurnSubmitHandler {
	configuredLogger := log.With().Str("handler", "TurnSubmitHandler").Logger()
	return &TurnSubmitHandler{db, &configuredLogger, submitter, notifyService}
}

// TurnSubmitHandler handles /session
type TurnSubmitHandler struct {
	db            *sqlx.DB
	log           *zerolog.Logger
	submitter     sessionSubmitter.SessionSubmitter
	notifyService *notify.Service
}

type TurnDetails struct {
	SessionID   string
	Year        int
	PlayerOrder int64
}

func (h *TurnSubmitHandler) handle(
	ctx context.Context, params operations.TurnSubmitParams, principal *models.Principal,
) (*TurnDetails, error) {
	return h.submit(ctx, params.SessionID, params.Year, wants(params.Replace), principal, func(*playerTurn) ([]byte, error) {
		data, err := stars.B64Decode(params.Turnfile.B64Data)
		if err != nil {
			h.log.Err(err).Msg("failed to parse submitted order file")
			return nil, errs.NewErrInvalidSomething("invalid turn file: " + err.Error())
		}
		return data, nil
	})
}

// wants reads an optional parameter
func wants(parameter *bool) bool {
	return parameter != nil && *parameter
}

// playerTurn is what the server has for the player who submits orders
type playerTurn struct {
	Year     int64
	Universe []byte
	Turn     []byte
}

// submit stores the orders of the user for the current turn, and asks for the next one when they were
// the last to play. The orders are the file returned by orderFile. They only replace older ones when the user wants it.
func (h *TurnSubmitHandler) submit(
	ctx context.Context, sessionID string, year int64, replace bool, principal *models.Principal, orderFile func(*playerTurn) ([]byte, error),
) (*TurnDetails, error) {
	log := *zerolog.Ctx(ctx)
	log = log.With().
		Str("handler", "TurnSubmitHandler").
		Str("sessionID", sessionID).
		Str("userNickName", principal.NickName).
		Logger()

	tx, err := database.Begin(ctx, h.db)
	if err != nil {
		return nil, err
	}
	defer tx.RollbackIfOpened(log)
	sqlH := database.NewSQLHelper(ctx, tx, log)

	// ** Authorization **
	authorized, err := h.Authorize(sqlH, sessionID, principal)
	if err != nil {
		return nil, err
	}
	if !authorized {
		return nil, errs.ErrForbidden
	}
	if err := checkNotArchived(sqlH, sessionID); err != nil {
		return nil, err
	}

	var userSessionSetup models.SessionPlayerRaceDB
	query := sessionPlayerRaceQuery(principal.Subject, sessionID)
	if err := sqlH.Get(&userSessionSetup, query); err != nil {
		if errors.Is(err, sql.ErrNoRows) { // a manager who does not play
			return nil, errs.ErrForbidden
		}
		h.log.Err(err).Msg("failed to fetch user profile session relation")
		return nil, err
	}

	playerOrder := userSessionSetup.PlayerOrder

	query = lockLastSessionFilesQuery(sessionID)
	var sessionFilesDB models.SessionFilesDB
	if err := sqlH.Get(&sessionFilesDB, query); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, errs.NewErrSessionNotStarted("the session has no turn yet: " + sessionID)
		}
		return nil, err
	}

	numPlayers := len(sessionFilesDB.Turns)
	if playerOrder >= int64(numPlayers) {
		return nil, errs.NewErrInvalidSomething(fmt.Sprintf("there is no turn for player %d", playerOrder))
	}
	turnFile, err := stars.B64Decode(sessionFilesDB.Turns[playerOrder].B64Data)
	if err != nil {
		return nil, err
	}
	universe, err := stars.B64Decode(sessionFilesDB.Universe)
	if err != nil {
		return nil, err
	}
	data, err := orderFile(&playerTurn{Year: sessionFilesDB.Year, Universe: universe, Turn: turnFile})
	if err != nil {
		return nil, err
	}

	// perform some verifications on the submitted file
	fd := hs.FileData(data)
	header, err := fd.FileHeader()
	if err != nil {
		return nil, err
	}
	if int64(header.PlayerIndex()) != playerOrder {
		h.log.Warn().
			Int64("playerOrder", playerOrder).
			Int("playerIndex", header.PlayerIndex()).
			Msg("player index in the submitted order file does not match player order in session")
		return nil, errs.NewErrInvalidSomething(fmt.Sprintf("invalid player index in order file, is: %d, should be: %d", header.PlayerIndex(), userSessionSetup.PlayerOrder))
	}

	if !header.TurnSubmitted() {
		h.log.Warn().Msg("received a non-submitted order file... will not store this")
		return nil, errs.NewErrInvalidSomething("you should save and submit your turn in stars! before sending it")
	}

	if sessionFilesDB.Year != int64(header.Year()) {
		return nil, errs.NewErrInvalidSomething(fmt.Sprintf("turn year is not matching our awaiting year, got %d, wanted %d", header.Year(), sessionFilesDB.Year))
	}
	if err := stars.SanityCheckOrders(stars.SubmittedOrders{OrderFile: data, TurnFile: turnFile}); err != nil {
		if errors.Is(err, errs.ErrInvalid) {
			log.Warn().Err(err).Msg("refused orders that would block the turn")
			return nil, err
		}
		// the player did nothing wrong, do not prevent them from playing
		log.Err(err).Msg("could not check the submitted orders, accepting them")
	}

	var sessionPlayerRaces []models.SessionPlayerRaceDB
	query = sessionPlayerRaceForSessionQuery(sessionID)
	if err := sqlH.Select(&sessionPlayerRaces, query); err != nil {
		h.log.Err(err).Msg("failed to fetch session player races for session")
		return nil, err
	}

	order := types.Order{B64Data: stars.B64Encode(data)}
	if len(sessionFilesDB.Orders) == 0 {
		// initialize the orders
		for i := 0; i < numPlayers; i++ {
			if int64(i) == playerOrder {
				sessionFilesDB.Orders = append(sessionFilesDB.Orders, order)
			} else {
				sessionFilesDB.Orders = append(sessionFilesDB.Orders, types.Order{B64Data: ""})
			}
		}
	} else {
		if sessionFilesDB.Orders[playerOrder].B64Data != "" {
			if !replace {
				return nil, errs.NewErrAlreadyExists("you already submitted your orders for this turn")
			}
			// The files are read once for the generation: a later change would be lost
			if allOrdersSubmitted(sessionFilesDB, sessionPlayerRaces) {
				return nil, errs.NewErrPreconditionFailed("the turn is being generated, your orders cannot be changed any more")
			}
		}
		sessionFilesDB.Orders[playerOrder] = order
	}

	// then store the submitted order file in the database
	if err := sqlH.UpdateColumns(&sessionFilesDB, models.SessionFilesDBOrdersColumn); err != nil {
		return nil, err
	}

	allPlayersReady := allOrdersSubmitted(sessionFilesDB, sessionPlayerRaces)

	if err := tx.Commit(); err != nil {
		h.log.Err(err).Str("sessionID", sessionID).Msg("failed save turn into DB")
		return nil, err
	}

	// Publish order status update notification after successful commit
	if h.notifyService != nil {
		_ = h.notifyService.PublishOrderStatusUpdate(sessionID, sessionFilesDB.Year)
	}

	if allPlayersReady {
		// here we want to submit our database transaction to allow the turn generator to find our updated session

		// then try to warn turn generator it has job to do
		if err := h.submitter.Sub(sessionID, year); err != nil {
			// here we failed to publish our message.
			// This should not be a big issue because in the long run the
			// turn generator should auto find sessions that need generation
			// let's just log this error
			h.log.Err(err).Str("sessionID", sessionID).Msg("failed to signal the turn generator, our session is ready")
		}
	}

	return &TurnDetails{
		SessionID:   sessionID,
		Year:        header.Year(),
		PlayerOrder: playerOrder,
	}, nil
}

// Handle handles the request
func (h *TurnSubmitHandler) Handle(
	params operations.TurnSubmitParams, principal *models.Principal,
) middleware.Responder {
	_, err := h.handle(params.HTTPRequest.Context(), params, principal)
	if err != nil {
		switch {
		case errors.Is(err, errs.ErrForbidden):
			return operations.NewTurnSubmitForbidden().WithPayload(&models.Error{
				Code:    http.StatusForbidden,
				Message: &verbotten,
			})
		case errors.Is(err, errs.ErrNotFound):
			return NotFound(err.Error(), zerolog.Ctx(params.HTTPRequest.Context()))
		case errors.Is(err, errs.ErrConflict):
			return Conflict(err.Error(), zerolog.Ctx(params.HTTPRequest.Context()))
		case errors.Is(err, errs.ErrPreconditionFailed):
			return PreconditionFailed(err.Error(), zerolog.Ctx(params.HTTPRequest.Context()))
		case errors.Is(err, errs.ErrInvalid):
			return BadRequest(err.Error(), zerolog.Ctx(params.HTTPRequest.Context()))
		default:
			return InternalError(err, zerolog.Ctx(params.HTTPRequest.Context()), false)
		}
	}
	return operations.NewTurnSubmitOK()
}

func (h *TurnSubmitHandler) Authorize(
	sqlH database.SQLHelper, sessionID string, principal *models.Principal,
) (bool, error) {
	if principal.IsGlobalManager {
		return true, nil
	}
	var authRes models.UserProfileSessionRelDB
	query := userProfileSessionRelationQuery(principal.Subject, sessionID)
	if err := sqlH.Get(&authRes, query); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			h.log.Debug().Msg("auth: no matching userprofile session relation --> reject")
			return false, nil
		}
		return false, err
	}
	return true, nil
}
