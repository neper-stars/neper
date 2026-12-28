package handlers

import (
	"database/sql"
	"errors"
	"fmt"

	sq "github.com/Masterminds/squirrel"
	"github.com/rs/zerolog"
	"orus.io/orus-io/go-orusapi/database"

	errs "github.com/neper-stars/neper/lib/errors"
	"github.com/neper-stars/neper/models"
)

// SQL aggregate function helpers for use with squirrel Select()

// Max returns a MAX(column) expression for use in Select queries.
func Max(colName string) string {
	return "MAX(" + colName + ")"
}

// Min returns a MIN(column) expression for use in Select queries.
func Min(colName string) string {
	return "MIN(" + colName + ")"
}

// Count returns a COUNT(column) expression for use in Select queries.
func Count(colName string) string {
	return "COUNT(" + colName + ")"
}

// IsMemberOfAnySession returns true if the given userProfileID is a member of any session
func IsMemberOfAnySession(sqlH database.SQLHelper, userProfileID string) (bool, error) {
	var sessionRel models.UserProfileSessionRelDB
	if err := sqlH.GetWhere(&sessionRel, sq.Eq{models.UserProfileSessionRelDBUserProfileIDColumn: userProfileID}); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

// IsSessionMember returns true if the given userProfileID is member of the given sessionID
// sql.ErrNoRows errors are caught and returned as false
// all other sql errors will return as normal errors (ie: can be treated as 500)
func IsSessionMember(sqlH database.SQLHelper, userProfileID, sessionID string) (bool, error) {
	var sessionRel models.UserProfileSessionRelDB
	if err := sqlH.GetWhere(&sessionRel, sessionMembersFilter(userProfileID, sessionID)); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			// session has no relation for the given user... --> refuse without error
			return false, nil
		}
		return false, err
	}
	return true, nil
}

// IsSessionManager returns true if the given userProfileID is manager of the given sessionID
// sql.ErrNoRows errors are caught and returned as false
// all other sql errors will return as normal errors (ie: can be treated as 500)
func IsSessionManager(sqlH database.SQLHelper, userProfileID, sessionID string) (bool, error) {
	var sessionRel models.UserProfileSessionRelDB
	if err := sqlH.GetWhere(&sessionRel, sessionMembersFilter(userProfileID, sessionID)); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			// session has no relation for the given user... --> refuse without error
			return false, nil
		}
		return false, err
	}
	return sessionRel.IsManager, nil
}

func sessionMembersFilter(userProfileID, sessionID string) sq.And {
	return sq.And{
		sq.Eq{models.UserProfileSessionRelDBSessionIDColumn: sessionID},
		sq.Eq{models.UserProfileSessionRelDBUserProfileIDColumn: userProfileID},
	}
}

// IsSessionPublic returns true if the given session is public (not private)
// Returns false if session is private or not found
func IsSessionPublic(sqlH database.SQLHelper, sessionID string) (bool, error) {
	query := database.SQ.
		Select(models.SessionDBPrivateColumn).
		From(models.SessionDBTable).
		Where(sq.Eq{models.SessionDBIDColumn: sessionID})

	var result struct {
		Private bool `db:"private"`
	}
	if err := sqlH.Get(&result, query); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		return false, err
	}
	return !result.Private, nil
}

// IsInvitedToSession returns true if the given user has a pending invitation to the session
func IsInvitedToSession(sqlH database.SQLHelper, userProfileID, sessionID string) (bool, error) {
	query := database.SQ.
		Select(models.InvitationDBIDColumn).
		From(models.InvitationDBTable).
		Where(sq.And{
			sq.Eq{models.InvitationDBUserProfileIDColumn: userProfileID},
			sq.Eq{models.InvitationDBSessionIDColumn: sessionID},
		})

	var invitationID string
	if err := sqlH.Get(&invitationID, query); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

// CanAccessSession checks if a user can access a session.
// Access is granted if:
// - Session is public
// - User is a member of the session
// - User has a pending invitation to the session
func CanAccessSession(sqlH database.SQLHelper, userProfileID, sessionID string) (bool, error) {
	// Check if session is public
	isPublic, err := IsSessionPublic(sqlH, sessionID)
	if err != nil {
		return false, err
	}
	if isPublic {
		return true, nil
	}

	// Check if user is a member
	isMember, err := IsSessionMember(sqlH, userProfileID, sessionID)
	if err != nil {
		return false, err
	}
	if isMember {
		return true, nil
	}

	// Check if user has a pending invitation
	return IsInvitedToSession(sqlH, userProfileID, sessionID)
}

func userProfileSessionRelationQuery(userProfileID, sessionID string) sq.SelectBuilder {
	return database.SQ.
		Select().
		Columns(
			models.UserProfileSessionRelDBUserProfileIDColumn,
			models.UserProfileSessionRelDBSessionIDColumn,
			models.UserProfileSessionRelDBIsManagerColumn,
		).
		From(models.UserProfileSessionRelDBTable).
		Where(
			sq.And{
				sq.Eq{models.UserProfileSessionRelDBUserProfileIDColumn: userProfileID},
				sq.Eq{models.UserProfileSessionRelDBSessionIDColumn: sessionID},
			},
		)
}

func sessionPlayerRaceQuery(userProfileID, sessionID string) sq.SelectBuilder {
	return database.SQ.
		Select().
		Columns(models.SessionPlayerRaceDBColumns...).
		From(models.SessionPlayerRaceDBTable).
		Where(
			sq.And{
				sq.Eq{models.SessionPlayerRaceDBUserProfileIDColumn: userProfileID},
				sq.Eq{models.SessionPlayerRaceDBSessionIDColumn: sessionID},
			},
		)
}

func sessionPlayerRaceForSessionQuery(sessionID string) sq.SelectBuilder {
	return database.SQ.
		Select().
		Columns(models.SessionPlayerRaceDBColumns...).
		From(models.SessionPlayerRaceDBTable).
		Where(
			sq.Eq{models.SessionPlayerRaceDBSessionIDColumn: sessionID},
		)
}

func sessionPlayerRaceByOrderQuery(sessionID string, playerOrder int) sq.SelectBuilder {
	return database.SQ.
		Select().
		Columns(models.SessionPlayerRaceDBColumns...).
		From(models.SessionPlayerRaceDBTable).
		Where(
			sq.And{
				sq.Eq{models.SessionPlayerRaceDBSessionIDColumn: sessionID},
				sq.Eq{models.SessionPlayerRaceDBPlayerOrderColumn: playerOrder},
			},
		)
}

func lastSessionFilesQuery(sessionID string) sq.SelectBuilder {
	return database.SQ.
		Select().
		Columns(models.SessionFilesDBColumns...).
		From(models.SessionFilesDBTable).
		Where(
			sq.And{
				sq.Eq{models.SessionFilesDBSessionIDColumn: sessionID},
			},
		).OrderBy(models.SessionFilesDBYearColumn + " DESC").Limit(1)
}

// fileAccessesQuery gets who downloaded the files of all players, the last one first
func fileAccessesQuery(sessionID string) sq.SelectBuilder {
	return database.SQ.
		Select().
		Columns(models.FileAccessDBColumns...).
		From(models.FileAccessDBTable).
		Where(sq.Eq{models.FileAccessDBSessionIDColumn: sessionID}).
		OrderBy(models.FileAccessDBCreatedAtColumn + " DESC")
}

// lockLastSessionFilesQuery is like lastSessionFilesQuery, for those who change the orders:
// all of them are in a single column, a concurrent change would be lost without a lock.
func lockLastSessionFilesQuery(sessionID string) sq.SelectBuilder {
	return lastSessionFilesQuery(sessionID).Suffix("FOR UPDATE")
}

// checkNotArchived returns an error when the game is finished: everyone can then download the
// files of all players, so it must not continue. The lock makes a concurrent archiving wait for
// the end of the transaction.
func checkNotArchived(sqlH database.SQLHelper, sessionID string) error {
	var session models.SessionDB
	if err := sqlH.Get(&session, database.SQ.
		Select().
		Columns(models.SessionDBColumns...).
		From(models.SessionDBTable).
		Where(sq.Eq{models.SessionDBIDColumn: sessionID}).
		Suffix("FOR SHARE"),
	); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return errs.NewErrSessionNotFound("session not found: " + sessionID)
		}
		return err
	}
	if session.State == models.SessionStateArchived {
		return errs.NewErrPreconditionFailed("this game is archived, it cannot continue")
	}
	return nil
}

// allOrdersSubmitted returns true if the turn can be generated: nobody has to submit
// orders anymore. The game engine plays the bots and the players under AI control.
func allOrdersSubmitted(sessionFiles models.SessionFilesDB, players []models.SessionPlayerRaceDB) bool {
	ready := sessionFiles.ReadyPlayers()
	if len(ready) == 0 {
		return false
	}
	for _, player := range players {
		if player.IsBot || player.AIControlType != nil {
			continue
		}
		if player.PlayerOrder >= int64(len(ready)) || !ready[player.PlayerOrder] {
			return false
		}
	}
	return true
}

func invitationQuery(userProfileID, invitationID string) sq.SelectBuilder {
	return database.SQ.
		Select().
		Columns(models.InvitationDBColumns...).
		From(models.InvitationDBTable).
		Where(
			sq.And{
				sq.Eq{models.InvitationDBIDColumn: invitationID},
				sq.Eq{models.InvitationDBUserProfileIDColumn: userProfileID},
			},
		)
}

// IsPlayerReady returns true if the player has a session_player_race entry with ready=true
func IsPlayerReady(sqlH database.SQLHelper, sessionID, userProfileID string) (bool, error) {
	query := database.SQ.Select(models.SessionPlayerRaceDBReadyColumn).
		From(models.SessionPlayerRaceDBTable).
		Where(sq.And{
			sq.Eq{models.SessionPlayerRaceDBSessionIDColumn: sessionID},
			sq.Eq{models.SessionPlayerRaceDBUserProfileIDColumn: userProfileID},
		})

	var ready bool
	if err := sqlH.Get(&ready, query); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			// No session_player_race entry means player hasn't set up their race yet, so not ready
			return false, nil
		}
		return false, err
	}
	return ready, nil
}

// GetUserInvitedSessionIDs returns a map of session IDs that the user has pending invitations for
func GetUserInvitedSessionIDs(sqlH database.SQLHelper, userProfileID string) (map[string]bool, error) {
	query := database.SQ.Select(models.InvitationDBSessionIDColumn).
		From(models.InvitationDBTable).
		Where(sq.Eq{models.InvitationDBUserProfileIDColumn: userProfileID})

	var sessionIDs []string
	if err := sqlH.Select(&sessionIDs, query); err != nil {
		return nil, err
	}

	result := make(map[string]bool)
	for _, id := range sessionIDs {
		result[id] = true
	}
	return result, nil
}

// GetSessionInviteeIDs returns the list of user profile IDs who have pending invitations to the session
func GetSessionInviteeIDs(sqlH database.SQLHelper, sessionID string, log *zerolog.Logger) ([]string, error) {
	query := database.SQ.Select(models.InvitationDBUserProfileIDColumn).
		From(models.InvitationDBTable).
		Where(sq.Eq{models.InvitationDBSessionIDColumn: sessionID})

	rows, err := sqlH.Query(query)
	if err != nil {
		return nil, err
	}
	defer func() {
		if err := rows.Close(); err != nil {
			log.Err(err).Msg("failed to close rows")
		}
	}()

	var inviteeIDs []string
	for rows.Next() {
		var userProfileID string
		if err := rows.Scan(&userProfileID); err != nil {
			return nil, err
		}
		inviteeIDs = append(inviteeIDs, userProfileID)
	}
	return inviteeIDs, rows.Err()
}

// HumanFirst moves the first human player to the first place when a bot has it, because
// Stars! refuses a bot there. The others keep their order. It returns false when there are only bots.
// NormalizePlayerOrders then saves the new places.
func HumanFirst(players []models.SessionPlayerRace) ([]models.SessionPlayerRace, bool) {
	for i, player := range players {
		if !player.IsBot {
			ordered := append([]models.SessionPlayerRace{player}, players[:i]...)
			return append(ordered, players[i+1:]...), true
		}
	}
	return players, false
}

// NormalizePlayerOrders reassigns player orders to be contiguous (0, 1, 2, ...).
// This is necessary because gaps can occur when players leave before the game starts.
// The Turns array is indexed by player order, so gaps would cause index out of bounds errors.
// Players should be already in the wanted order, for example by player_order ASC from SessionPlayerRaces.
func NormalizePlayerOrders(sqlH *database.SQLHelper, sessionID string, players []models.SessionPlayerRace) ([]models.SessionPlayerRace, error) {
	// Check if normalization is needed
	needsNormalization := false
	for i, player := range players {
		if player.PlayerOrder != int64(i) {
			needsNormalization = true
			break
		}
	}

	if !needsNormalization {
		return players, nil
	}

	// Reassign player orders to be contiguous
	for i := range players {
		if players[i].PlayerOrder != int64(i) {
			// Update the database
			var sprDB models.SessionPlayerRaceDB
			sprDB.SessionPlayerRace = players[i]
			sprDB.PlayerOrder = int64(i)
			if err := sqlH.UpdateColumns(&sprDB, models.SessionPlayerRaceDBPlayerOrderColumn); err != nil {
				return nil, err
			}
			// Update the in-memory slice
			players[i].PlayerOrder = int64(i)
		}
	}

	return players, nil
}

// ValidatePlayerOrder checks that player orders are 0-indexed and have no gaps.
// Returns an error if validation fails, nil otherwise.
func ValidatePlayerOrder(players []*models.PlayerOrder) error {
	if len(players) == 0 {
		return nil
	}

	// Create a set of orders to check for duplicates and gaps
	orders := make(map[int64]bool)
	for _, player := range players {
		if player == nil {
			return errs.NewErrInvalidSomething("empty player order")
		}
		if player.PlayerOrder < 0 {
			return errs.NewErrInvalidSomething("player order must be non-negative")
		}
		if player.PlayerOrder >= int64(len(players)) {
			return errs.NewErrInvalidSomething("player order must be less than the number of players")
		}
		if orders[player.PlayerOrder] {
			return errs.NewErrInvalidSomething("duplicate player order")
		}
		orders[player.PlayerOrder] = true
	}

	// Check for gaps: we should have exactly 0, 1, 2, ..., n-1
	for i := int64(0); i < int64(len(players)); i++ {
		if !orders[i] {
			return errs.NewErrInvalidSomething(fmt.Sprintf("player order has gaps: missing order %d", i))
		}
	}

	return nil
}
