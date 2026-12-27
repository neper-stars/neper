package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/go-openapi/runtime/middleware"
	"github.com/neper-stars/stars-modernclient/engine/game"
	"github.com/neper-stars/stars-modernclient/engine/legacy"
	"github.com/rs/zerolog"

	errs "github.com/neper-stars/neper/lib/errors"
	"github.com/neper-stars/neper/models"
	"github.com/neper-stars/neper/restapi/operations"
)

// NewTurnOrdersSubmitHandler creates a new handler for orders as JSON. They are refused unless native is
// true: stars.exe treats the players without a registration of the game as cheaters.
func NewTurnOrdersSubmitHandler(files *TurnSubmitHandler, native bool) *TurnOrdersSubmitHandler {
	return &TurnOrdersSubmitHandler{files: files, native: native}
}

// TurnOrdersSubmitHandler handles PUT /sessions/{session_id}/turn/{year}/orders
type TurnOrdersSubmitHandler struct {
	files  *TurnSubmitHandler
	native bool
}

func (h *TurnOrdersSubmitHandler) handle(
	ctx context.Context, params operations.TurnOrdersSubmitParams, principal *models.Principal,
) (*TurnDetails, error) {
	return h.files.submit(ctx, params.SessionID, params.Year, principal, func(turn *playerTurn) ([]byte, error) {
		if !h.native {
			return nil, errs.NewErrPreconditionFailed("this server generates the turns with stars.exe, it needs an order file")
		}
		submission, err := readSubmission(params.Submission)
		if err != nil {
			return nil, err
		}
		if turn.Year != params.Year {
			return nil, errs.NewErrInvalidSomething(fmt.Sprintf("the orders are for the year %d, and the turn is %d", params.Year, turn.Year))
		}
		file, err := legacy.Compile(turn.Universe, turn.Turn, submission.Orders)
		if errors.Is(err, game.ErrInvalidOrder) {
			return nil, errs.NewErrInvalidSomething(err.Error())
		}
		return file, err
	})
}

// readSubmission refuses what it does not know, so that no order is lost without a word
func readSubmission(body any) (*game.Submission, error) {
	text, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	// First the schema alone: with another one, the rest may be unreadable
	var version struct {
		Schema int `json:"schema"`
	}
	if err := json.Unmarshal(text, &version); err != nil {
		return nil, errs.NewErrInvalidSomething("invalid submission: " + err.Error())
	}
	if version.Schema != game.Schema {
		return nil, errs.NewErrPreconditionFailed(
			fmt.Sprintf("the orders have the schema %d, and this server has %d: load the client again", version.Schema, game.Schema))
	}
	var submission game.Submission
	decoder := json.NewDecoder(bytes.NewReader(text))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&submission); err != nil {
		return nil, errs.NewErrInvalidSomething("invalid submission: " + err.Error())
	}
	return &submission, nil
}

// Handle handles the request
func (h *TurnOrdersSubmitHandler) Handle(
	params operations.TurnOrdersSubmitParams, principal *models.Principal,
) middleware.Responder {
	if _, err := h.handle(params.HTTPRequest.Context(), params, principal); err != nil {
		log := zerolog.Ctx(params.HTTPRequest.Context())
		switch {
		case errors.Is(err, errs.ErrForbidden):
			return operations.NewTurnOrdersSubmitForbidden().WithPayload(&models.Error{
				Code:    http.StatusForbidden,
				Message: &verbotten,
			})
		case errors.Is(err, errs.ErrNotFound):
			return NotFound(err.Error(), log)
		case errors.Is(err, errs.ErrPreconditionFailed):
			return PreconditionFailed(err.Error(), log)
		case errors.Is(err, errs.ErrInvalid):
			return BadRequest(err.Error(), log)
		default:
			return InternalError(err, log, false)
		}
	}
	return operations.NewTurnOrdersSubmitOK()
}
