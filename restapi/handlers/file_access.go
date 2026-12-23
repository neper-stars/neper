package handlers

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"time"

	"github.com/go-openapi/runtime/middleware"
	"github.com/go-openapi/strfmt"
	"github.com/jmoiron/sqlx"
	"github.com/m4rw3r/uuid"
	"github.com/rs/zerolog"
	"orus.io/orus-io/go-orusapi/database"

	errs "github.com/neper-stars/neper/lib/errors"
	"github.com/neper-stars/neper/lib/notify"
	"github.com/neper-stars/neper/models"
	"github.com/neper-stars/neper/restapi/operations"
)

// commitFileAccess stores that someone is getting the files of all players during the game,
// commits, then informs all members of the session. The files must only be given afterwards:
// nobody can see them without the players knowing.
func commitFileAccess(
	tx *database.Tx, sqlH database.SQLHelper, notifyService notify.NotifyService, log zerolog.Logger,
	principal *models.Principal, sessionID string, year int64, allYears bool,
) error {
	nickname := principal.Subject
	var user models.UserProfileDB
	if err := sqlH.GetByPKey(&user, principal.Subject); err == nil {
		nickname = user.Nickname
	} else if !errors.Is(err, sql.ErrNoRows) {
		return err
	}

	id, err := uuid.V4()
	if err != nil {
		return err
	}
	if _, err := sqlH.Insert(&models.FileAccessDB{FileAccess: models.FileAccess{
		ID:            id.String(),
		SessionID:     sessionID,
		UserProfileID: principal.Subject,
		Nickname:      nickname,
		Year:          year,
		AllYears:      allYears,
		CreatedAt:     strfmt.DateTime(time.Now()),
	}}); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}

	if err := notifyService.PublishFileAccess(sessionID, notify.FileAccessMeta{
		UserProfileID: principal.Subject,
		Nickname:      nickname,
		Year:          year,
		AllYears:      allYears,
	}); err != nil {
		// The players still find it in the list
		log.Err(err).Str("sessionID", sessionID).Msg("failed to notify a file access")
	}
	return nil
}

// NewFileAccessesListHandler creates a new handler for listing who got the files of all players
func NewFileAccessesListHandler(db *sqlx.DB) *FileAccessesListHandler {
	return &FileAccessesListHandler{db: db}
}

// FileAccessesListHandler handles GET /sessions/{session_id}/file_accesses
type FileAccessesListHandler struct {
	db *sqlx.DB
}

func (h *FileAccessesListHandler) handle(
	ctx context.Context, params operations.FileAccessesListParams, principal *models.Principal,
) ([]*models.FileAccess, error) {
	log := *zerolog.Ctx(ctx)
	tx, err := database.Begin(ctx, h.db)
	if err != nil {
		return nil, err
	}
	defer tx.RollbackIfOpened(log)
	sqlH := database.NewSQLHelper(ctx, tx, log)

	// ** Authorization - all members **
	if !principal.IsGlobalManager {
		authorized, err := IsSessionMember(sqlH, principal.Subject, params.SessionID)
		if err != nil {
			return nil, err
		}
		if !authorized {
			return nil, errs.ErrForbidden
		}
	}

	var rows []models.FileAccessDB
	if err := sqlH.Select(&rows, fileAccessesQuery(params.SessionID)); err != nil {
		return nil, err
	}
	accesses := make([]*models.FileAccess, len(rows))
	for i := range rows {
		accesses[i] = &rows[i].FileAccess
	}
	return accesses, nil
}

// Handle handles the request
func (h *FileAccessesListHandler) Handle(
	params operations.FileAccessesListParams, principal *models.Principal,
) middleware.Responder {
	accesses, err := h.handle(params.HTTPRequest.Context(), params, principal)
	if err != nil {
		if errors.Is(err, errs.ErrForbidden) {
			return operations.NewFileAccessesListForbidden().WithPayload(&models.Error{
				Code:    http.StatusForbidden,
				Message: &verbotten,
			})
		}
		return InternalError(err, zerolog.Ctx(params.HTTPRequest.Context()), false)
	}
	return operations.NewFileAccessesListOK().WithPayload(accesses)
}
