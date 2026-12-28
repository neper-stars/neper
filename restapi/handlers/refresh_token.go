package handlers

import (
	"context"
	"errors"

	"github.com/go-openapi/runtime/middleware"

	"github.com/neper-stars/neper/auth"
	"github.com/neper-stars/neper/models"
	"github.com/neper-stars/neper/restapi/operations"
)

// NewRefreshTokenHandler ...
func NewRefreshTokenHandler(auth *auth.Auth) *RefreshToken {
	return &RefreshToken{auth}
}

// RefreshToken handles /auth/renew_token
type RefreshToken struct {
	auth *auth.Auth
}

func (h *RefreshToken) handle(
	ctx context.Context, principal *models.Principal,
) (string, error) {
	now, err := h.auth.Renew(ctx, principal)
	if err != nil {
		return "", err
	}
	return h.auth.MakeToken(*now)
}

// Handle handles the request
func (h *RefreshToken) Handle(
	params operations.RefreshTokenParams, principal *models.Principal,
) middleware.Responder {
	token, err := h.handle(params.HTTPRequest.Context(), principal)
	switch {
	case errors.Is(err, auth.ErrInvalidCredentials):
		// invalid creds
		return operations.NewRefreshTokenDefault(403).WithPayload(models.FromError(err))
	case err == nil:
		// all is ok
		return operations.NewRefreshTokenOK().WithPayload(token)
	default:
		// unknown error
		return operations.NewRefreshTokenDefault(500).WithPayload(models.FromError(err))
	}
}
