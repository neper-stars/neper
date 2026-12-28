// Package logs keeps secrets out of the logs.
package logs

import "github.com/rs/zerolog"

// WithoutQueries returns a logger for the queries that hold an API key. At the level "trace" the database helpers log
// all the arguments of the queries. The rest of the log keeps its level.
func WithoutQueries(log zerolog.Logger) zerolog.Logger {
	if log.GetLevel() < zerolog.DebugLevel {
		return log.Level(zerolog.DebugLevel)
	}
	return log
}
