package handlers

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"time"

	sq "github.com/Masterminds/squirrel"
	"github.com/go-openapi/runtime"
	"github.com/gorilla/websocket"
	"github.com/jmoiron/sqlx"
	jsoniter "github.com/json-iterator/go"
	"github.com/nats-io/nats.go"
	"github.com/rs/zerolog"
	"github.com/zenazn/goji/web/mutil"
	"orus.io/orus-io/go-orusapi/database"

	"github.com/neper-stars/neper/auth"
	"github.com/neper-stars/neper/lib/notify"
	"github.com/neper-stars/neper/models"
)

const (
	// Time allowed to write a message to the peer.
	notifyWriteWait = 10 * time.Second

	// Time allowed to read the next pong message from the peer.
	notifyPongWait = 90 * time.Second

	// Send pings to peer with this period. Must be less than pongWait.
	notifyPingPeriod = 30 * time.Second

	// Clients have nothing to say here
	notifyReadLimit = 4096
)

// NotificationsProtocol is what browsers ask for: see webSocketAuthorization
const NotificationsProtocol = "neper"

// upgrader refuses the pages of other sites: that is its default
var upgrader = websocket.Upgrader{Subprotocols: []string{NotificationsProtocol}}

// NewNotificationsResponder creates a responder that upgrades to WebSocket and streams notifications
func NewNotificationsResponder(
	req *http.Request,
	db *sqlx.DB,
	natsConn *nats.Conn,
	auth *auth.Auth,
	principal *models.Principal,
) (*NotificationsResponder, error) {
	ctx := req.Context()
	logger := zerolog.Ctx(ctx)

	changeChan := make(chan *nats.Msg, 100)
	sub, err := natsConn.ChanSubscribe(notify.SubjectResourceChanges, changeChan)
	if err != nil {
		return nil, err
	}

	return &NotificationsResponder{
		db:         db,
		req:        req,
		natsSub:    sub,
		changeChan: changeChan,
		logger:     logger,
		auth:       auth,
		principal:  principal,
	}, nil
}

// NotificationsResponder handles WebSocket upgrade and streams resource change notifications
type NotificationsResponder struct {
	db         *sqlx.DB
	req        *http.Request
	natsSub    *nats.Subscription
	changeChan chan *nats.Msg
	logger     *zerolog.Logger
	auth       *auth.Auth
	principal  *models.Principal
}

func (r *NotificationsResponder) Shutdown() {
	if err := r.natsSub.Unsubscribe(); err != nil {
		r.logger.Err(err).Msg("failed to unsubscribe from nats subject")
	}
}

func (r *NotificationsResponder) Logger() *zerolog.Logger {
	return zerolog.Ctx(r.req.Context())
}

// WriteResponse upgrades the connection to WebSocket and streams notifications
func (r *NotificationsResponder) WriteResponse(rw http.ResponseWriter, producer runtime.Producer) {
	ctx := r.req.Context()

	// Unwrap the response writer to get to the Hijacker interface
	rw_ := rw.(mutil.WriterProxy)
	c, err := upgrader.Upgrade(rw_.Unwrap(), r.req, nil)
	if err != nil {
		r.logger.Err(err).Msg("notifications responder failed to upgrade connection to websocket")
		return
	}
	defer func() {
		if err := c.Close(); err != nil {
			r.logger.Err(err).Msg("failed to close connection")
		}
		r.Shutdown()
	}()

	ctx, ctxCancel := context.WithCancel(ctx)
	defer ctxCancel()

	c.SetReadLimit(notifyReadLimit)

	// Set up pong handler to extend read deadline when pong is received
	_ = c.SetReadDeadline(time.Now().Add(notifyPongWait))
	c.SetPongHandler(func(string) error {
		_ = c.SetReadDeadline(time.Now().Add(notifyPongWait))
		return nil
	})

	// Start a goroutine to handle incoming messages (for close detection)
	go r.handleIncoming(ctx, c, ctxCancel)

	pingTicker := time.NewTicker(notifyPingPeriod)
	defer pingTicker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-pingTicker.C:
			if !r.stillSignedIn(ctx) {
				return
			}
			_ = c.SetWriteDeadline(time.Now().Add(notifyWriteWait))
			if err := c.WriteMessage(websocket.PingMessage, nil); err != nil {
				r.logger.Err(err).Msg("failed to send a ping to the ws client")
				return
			}
		case msg := <-r.changeChan:
			var change notify.ResourceChange
			if err := jsoniter.Unmarshal(msg.Data, &change); err != nil {
				r.logger.Err(err).Msg("failed to unmarshal resource change from nats message")
				continue
			}

			// Check if user has access to this resource
			canAccess, err := r.canAccess(ctx, &change)
			if err != nil {
				r.logger.Err(err).
					Str("type", ptrStr(change.Type)).
					Str("id", ptrStr(change.ID)).
					Msg("failed to check access for resource change")
				continue
			}
			if !canAccess {
				continue
			}

			// Send the notification to the client
			_ = c.SetWriteDeadline(time.Now().Add(notifyWriteWait))
			if err := c.WriteMessage(websocket.TextMessage, msg.Data); err != nil {
				r.logger.Err(err).Msg("failed to send notification into websocket")
				return
			}
			r.logger.Debug().
				Str("type", ptrStr(change.Type)).
				Str("id", ptrStr(change.ID)).
				Str("action", ptrStr(change.Action)).
				Msg("sent resource change notification")
		}
	}
}

// stillSignedIn reads the rights of the user again: a connection lasts much longer than a token
func (r *NotificationsResponder) stillSignedIn(ctx context.Context) bool {
	principal, err := r.auth.Renew(ctx, r.principal)
	switch {
	case errors.Is(err, auth.ErrInvalidCredentials):
		return false
	case err != nil:
		r.logger.Err(err).Msg("failed to read the rights of a user again")
	default:
		r.principal = principal
	}
	return true
}

// handleIncoming reads from the WebSocket to detect client disconnect
func (r *NotificationsResponder) handleIncoming(ctx context.Context, c *websocket.Conn, cancel context.CancelFunc) {
	defer cancel()
	for {
		select {
		case <-ctx.Done():
			return
		default:
			_, _, err := c.ReadMessage()
			if err != nil {
				// Only log if it's an unexpected close error
				// Normal close (1000) and going away (1001) are expected
				if websocket.IsUnexpectedCloseError(err,
					websocket.CloseNormalClosure,
					websocket.CloseGoingAway,
					websocket.CloseNoStatusReceived,
				) {
					r.logger.Err(err).Msg("unexpected websocket close")
				}
				return
			}
		}
	}
}

// ptrStr safely dereferences a string pointer, returning empty string if nil
func ptrStr(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// canAccess checks if the current user has access to the resource in the notification
func (r *NotificationsResponder) canAccess(ctx context.Context, change *notify.ResourceChange) (bool, error) {
	// Global managers can see everything
	if r.principal.IsGlobalManager {
		return true, nil
	}

	log := *zerolog.Ctx(ctx)
	tx, err := database.Begin(ctx, r.db)
	if err != nil {
		return false, err
	}
	defer tx.RollbackIfOpened(log)
	sqlH := database.NewSQLHelper(ctx, tx, log)

	resourceType := ptrStr(change.Type)
	resourceID := ptrStr(change.ID)
	action := ptrStr(change.Action)

	switch resourceType {
	case notify.ResourceChangeTypeSession:
		// For deleted sessions, check metadata since the record is gone
		if action == notify.ResourceChangeActionDeleted {
			return r.canAccessDeletedSession(change), nil
		}
		// For member left, check if user is the one who left or can access session
		if action == notify.ResourceChangeActionMemberLeft {
			return r.canAccessSessionMemberLeft(sqlH, change, resourceID)
		}
		return r.canAccessSession(sqlH, resourceID)
	case notify.ResourceChangeTypeInvitation:
		return r.canAccessInvitation(sqlH, change, resourceID, action)
	case notify.ResourceChangeTypeRace:
		return r.canAccessRace(sqlH, resourceID)
	case notify.ResourceChangeTypeRuleset:
		return r.canAccessRuleset(sqlH, resourceID)
	case notify.ResourceChangeTypeSessionPlayerRace:
		return r.canAccessSessionPlayerRace(sqlH, resourceID)
	case notify.ResourceChangeTypeSessionTurn:
		// Session turn access is based on session membership
		return r.canAccessSession(sqlH, resourceID)
	case notify.ResourceChangeTypeOrderStatus:
		// Order status access is based on session membership
		return r.canAccessSession(sqlH, resourceID)
	case notify.ResourceChangeTypePendingRegistration:
		// Pending registration notifications are for:
		// - Global managers (to update pending list) - handled at the top
		// - The user who was approved/rejected (to know their status)
		return r.canAccessPendingRegistration(change)
	case notify.ResourceChangeTypePlayerControl:
		// Player control notifications are only for session managers
		return r.canAccessPlayerControl(sqlH, change)
	case notify.ResourceChangeTypeTurnFailure:
		// The reasons of a turn failure are only for session managers
		return IsSessionManager(sqlH, r.principal.Subject, resourceID)
	case notify.ResourceChangeTypeFileAccess:
		// All members must know who got the files of all players
		return IsSessionMember(sqlH, r.principal.Subject, resourceID)
	default:
		return false, nil
	}
}

// canAccessDeletedSession checks if user could see a deleted session using metadata
func (r *NotificationsResponder) canAccessDeletedSession(change *notify.ResourceChange) bool {
	meta := notify.ParseMetadata[notify.SessionDeleteMeta](change)
	if meta == nil {
		return false
	}

	// Check if session was public
	if !meta.IsPrivate {
		return true
	}

	// Check if user was a member
	for _, memberID := range meta.MemberIDs {
		if memberID == r.principal.Subject {
			return true
		}
	}

	return false
}

// canAccessSession checks if user can see a session (public, member, or invited)
func (r *NotificationsResponder) canAccessSession(sqlH database.SQLHelper, sessionID string) (bool, error) {
	return CanAccessSession(sqlH, r.principal.Subject, sessionID)
}

// canAccessSessionMemberLeft checks if user can see a member left notification
// The user who left should still receive the notification even for private sessions
func (r *NotificationsResponder) canAccessSessionMemberLeft(sqlH database.SQLHelper, change *notify.ResourceChange, resourceID string) (bool, error) {
	meta := notify.ParseMetadata[notify.SessionMemberLeftMeta](change)
	if meta == nil {
		// No metadata, fall back to normal session access check
		return r.canAccessSession(sqlH, resourceID)
	}

	// The user who left should receive the notification
	if meta.LeftUserID == r.principal.Subject {
		return true, nil
	}

	// For other users, check normal session access
	return r.canAccessSession(sqlH, resourceID)
}

// canAccessInvitation checks if invitation is for this user
func (r *NotificationsResponder) canAccessInvitation(sqlH database.SQLHelper, change *notify.ResourceChange, resourceID, action string) (bool, error) {
	// For deleted invitations, the record is gone so we check metadata
	if action == notify.ResourceChangeActionDeleted {
		meta := notify.ParseMetadata[notify.InvitationDeleteMeta](change)
		if meta == nil {
			return false, nil
		}
		return meta.UserProfileID == r.principal.Subject, nil
	}

	// For create/update, look up the invitation in the database
	var invitation models.InvitationDB
	if err := sqlH.GetWhere(&invitation, sq.Eq{models.InvitationDBIDColumn: resourceID}); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		return false, err
	}
	return invitation.UserProfileID == r.principal.Subject, nil
}

// canAccessRace checks if race belongs to this user
func (r *NotificationsResponder) canAccessRace(sqlH database.SQLHelper, raceID string) (bool, error) {
	var race models.RaceDB
	if err := sqlH.GetWhere(&race, sq.Eq{models.RaceDBIDColumn: raceID}); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		return false, err
	}
	return race.UserID == r.principal.Subject, nil
}

// canAccessRuleset checks if user is member of the session this ruleset belongs to
func (r *NotificationsResponder) canAccessRuleset(sqlH database.SQLHelper, rulesetID string) (bool, error) {
	// Find the session that has this ruleset
	var session models.SessionDB
	if err := sqlH.GetWhere(&session, sq.Eq{models.SessionDBRulesetIDColumn: rulesetID}); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		return false, err
	}
	// Check if user can access this session
	return r.canAccessSession(sqlH, session.ID)
}

// canAccessSessionPlayerRace checks if user is member of the session
func (r *NotificationsResponder) canAccessSessionPlayerRace(sqlH database.SQLHelper, sprID string) (bool, error) {
	var spr models.SessionPlayerRaceDB
	if err := sqlH.GetWhere(&spr, sq.Eq{models.SessionPlayerRaceDBIDColumn: sprID}); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		return false, err
	}
	// Check if user is member of the session
	return r.canAccessSession(sqlH, spr.SessionID)
}

// canAccessPendingRegistration checks if user is the subject of the approval/rejection
func (r *NotificationsResponder) canAccessPendingRegistration(change *notify.ResourceChange) (bool, error) {
	// The resource ID is the user profile ID that was approved/rejected
	resourceID := ptrStr(change.ID)
	if resourceID == "" {
		r.logger.Debug().Msg("canAccessPendingRegistration: empty resource ID")
		return false, nil
	}

	// User can see their own registration status changes
	canAccess := resourceID == r.principal.Subject
	r.logger.Debug().
		Str("resourceID", resourceID).
		Str("principalSubject", r.principal.Subject).
		Bool("canAccess", canAccess).
		Msg("canAccessPendingRegistration check")
	return canAccess, nil
}

// canAccessPlayerControl checks if user is a manager of the session for player control notifications
// Only session managers (not regular members) can receive player control change notifications
func (r *NotificationsResponder) canAccessPlayerControl(sqlH database.SQLHelper, change *notify.ResourceChange) (bool, error) {
	meta := notify.ParseMetadata[notify.PlayerControlMeta](change)
	if meta == nil {
		// No metadata, use the resource ID as session ID
		sessionID := ptrStr(change.ID)
		if sessionID == "" {
			return false, nil
		}
		return IsSessionManager(sqlH, r.principal.Subject, sessionID)
	}

	// Use session ID from metadata
	return IsSessionManager(sqlH, r.principal.Subject, meta.SessionID)
}
