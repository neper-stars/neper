// Package deadline gives players a limited time for each turn
package deadline

import (
	"time"

	sq "github.com/Masterminds/squirrel"
	"orus.io/orus-io/go-orusapi/database"

	"github.com/neper-stars/neper/models"
)

// Start gives the players all their time for the turn of this year. It does nothing in a session without a deadline.
func Start(sqlH database.SQLHelper, sessionID string, year int64, now time.Time) error {
	_, err := sqlH.Exec(database.SQ.
		Update(models.TurnDeadlineDBTable).
		Set(models.TurnDeadlineDBYearColumn, year).
		Set(models.TurnDeadlineDBDueAtColumn, sq.Expr("?::timestamptz + minutes * interval '1 minute'", now)).
		Set(models.TurnDeadlineDBMissedColumn, false).
		Where(sq.Eq{models.TurnDeadlineDBSessionIDColumn: sessionID}))
	return err
}
