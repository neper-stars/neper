package handlers

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/rs/zerolog"
	"orus.io/orus-io/go-orusapi/database"

	"github.com/neper-stars/neper/lib/deadline"
	errs "github.com/neper-stars/neper/lib/errors"
	"github.com/neper-stars/neper/lib/notify"
	"github.com/neper-stars/neper/lib/sessionSubmitter"
	"github.com/neper-stars/neper/models"
)

// DeadlineKeeper does what the managers chose when the deadline of a turn has passed: the missing players are replaced by
// AIs, or the turn waits for a manager.
type DeadlineKeeper struct {
	db            *sqlx.DB
	log           zerolog.Logger
	submitter     sessionSubmitter.SessionSubmitter
	notifyService notify.NotifyService
	now           func() time.Time
}

// NewDeadlineKeeper ...
func NewDeadlineKeeper(
	log *zerolog.Logger, db *sqlx.DB, submitter sessionSubmitter.SessionSubmitter, notifyService notify.NotifyService,
	now func() time.Time,
) *DeadlineKeeper {
	return &DeadlineKeeper{
		db: db, log: log.With().Str("component", "DeadlineKeeper").Logger(), submitter: submitter,
		notifyService: notifyService, now: now,
	}
}

// Run checks the deadlines from time to time, until the context is done
func (k *DeadlineKeeper) Run(ctx context.Context, every time.Duration) {
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			k.Check(ctx)
		}
	}
}

// deadlinesToCheck finds the deadlines that passed, and those of an older turn
const deadlinesToCheck = `SELECT d.session_id FROM turn_deadline d JOIN session s ON s.id = d.session_id
WHERE s.state = 'started' AND (
	d.year IS DISTINCT FROM (SELECT max(f.year) FROM session_file f WHERE f.session_id = d.session_id)
	OR (d.due_at <= $1 AND NOT d.missed)
)`

// Check looks at all sessions once
func (k *DeadlineKeeper) Check(ctx context.Context) {
	var sessions []string
	if err := k.db.SelectContext(ctx, &sessions, deadlinesToCheck, k.now()); err != nil {
		if ctx.Err() == nil {
			k.log.Err(err).Msg("could not read the deadlines")
		}
		return
	}
	for _, sessionID := range sessions {
		if err := k.checkSession(ctx, sessionID); err != nil && ctx.Err() == nil {
			k.log.Err(err).Str("sessionID", sessionID).Msg("could not check the deadline")
		}
	}
}

func (k *DeadlineKeeper) checkSession(ctx context.Context, sessionID string) error {
	log := k.log.With().Str("sessionID", sessionID).Logger()
	tx, err := database.Begin(ctx, k.db)
	if err != nil {
		return err
	}
	defer tx.RollbackIfOpened(log)
	sqlH := database.NewSQLHelper(ctx, tx, log)

	// The same locks in the same order as those who submit orders, who may do it right now
	if err := checkNotArchived(sqlH, sessionID); err != nil {
		if errors.Is(err, errs.ErrPreconditionFailed) || errors.Is(err, errs.ErrNotFound) {
			return nil
		}
		return err
	}
	var files models.SessionFilesDB
	if err := sqlH.Get(&files, lockLastSessionFilesQuery(sessionID)); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		return err
	}
	var current models.TurnDeadlineDB
	if err := sqlH.GetByPKeyForUpdate(&current, sessionID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		return err
	}

	if current.Year == nil || *current.Year != files.Year || current.DueAt == nil {
		if err := deadline.Start(sqlH, sessionID, files.Year, k.now()); err != nil {
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
		k.tellSession(sessionID)
		return nil
	}
	if current.Missed || current.DueAt.After(k.now()) {
		return nil
	}

	var players []models.SessionPlayerRaceDB
	if err := sqlH.Select(&players, sessionPlayerRaceForSessionQuery(sessionID)); err != nil {
		return err
	}
	missing, present := missingPlayers(files, players)
	if len(missing) == 0 {
		return nil // the turn is being generated, or something else blocks it
	}

	if current.ReplaceMissing && present > 0 {
		kinds := map[int64]string{}
		for _, playerOrder := range missing {
			kind, err := playerToAI(sqlH, &files, int(playerOrder), nil)
			if err != nil {
				return err
			}
			kinds[playerOrder] = kind
		}
		if err := tx.Commit(); err != nil {
			return err
		}
		log.Info().Int64("year", files.Year).Interface("players", kinds).Msg("deadline passed, AIs replace the missing players")
		if k.notifyService != nil {
			for playerOrder, kind := range kinds {
				_ = k.notifyService.PublishPlayerControlUpdate(sessionID, playerOrder, &kind)
			}
			_ = k.notifyService.PublishOrderStatusUpdate(sessionID, files.Year)
		}
		k.tellSession(sessionID)
		return k.submitter.Sub(sessionID, files.Year)
	}

	// When nobody played, there is nobody to continue the game with
	current.Missed = true
	if err := sqlH.UpdateColumns(&current, models.TurnDeadlineDBMissedColumn); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	log.Info().Int64("year", files.Year).Ints64("players", missing).Msg("deadline passed, the turn waits for a manager")
	k.tellSession(sessionID)
	return nil
}

func (k *DeadlineKeeper) tellSession(sessionID string) {
	if k.notifyService != nil {
		_ = k.notifyService.PublishSessionUpdate(sessionID)
	}
}

// missingPlayers gives the humans who did not submit their orders, and the number of those who did
func missingPlayers(files models.SessionFilesDB, players []models.SessionPlayerRaceDB) ([]int64, int) {
	ready := files.ReadyPlayers() // empty when nobody did
	var missing []int64
	present := 0
	for _, player := range players {
		switch {
		case player.IsBot || player.AIControlType != nil:
		case player.PlayerOrder < int64(len(ready)) && ready[player.PlayerOrder]:
			present++
		default:
			missing = append(missing, player.PlayerOrder)
		}
	}
	return missing, present
}
