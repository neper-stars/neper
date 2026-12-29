package models

import (
	"time"

	"github.com/go-openapi/strfmt"
)

// TurnDeadlineDB is the time that players have for each turn of a session. It is not in the table of the sessions because
// clients send whole sessions to change them, and older ones do not know it.
// dbtable:"turn_deadline" dbpkey:"session_id"
type TurnDeadlineDB struct {
	SessionID      string `db:"session_id"`
	Minutes        int64  `db:"minutes"`
	ReplaceMissing bool   `db:"replace_missing"`
	// Year is the turn that has to be played before DueAt. None before the start of the game
	Year  *int64     `db:"year"`
	DueAt *time.Time `db:"due_at"`
	// Missed is true when the deadline has passed and the turn waits for a manager
	Missed bool `db:"missed"`
}

// API gives what the players see of it
func (d *TurnDeadlineDB) API() *TurnDeadline {
	deadline := &TurnDeadline{Minutes: d.Minutes, ReplaceMissing: d.ReplaceMissing, Missed: d.Missed}
	if d.DueAt != nil {
		due := strfmt.DateTime(*d.DueAt)
		deadline.DueAt = &due
	}
	return deadline
}
