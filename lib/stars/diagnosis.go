package stars

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	sq "github.com/Masterminds/squirrel"
	"github.com/go-openapi/strfmt"
	"github.com/m4rw3r/uuid"
	hs "github.com/neper-stars/houston"
	"orus.io/orus-io/go-orusapi/database"

	"github.com/neper-stars/neper/lib/wine"
	"github.com/neper-stars/neper/models"
	"github.com/neper-stars/neper/models/types"
)

// TurnTimeoutError is returned when stars! did not finish a turn in time. Most often
// it is showing an error message and waits for someone to close the window.
type TurnTimeoutError struct {
	EngineMessage string // text of the window, if any
	Screenshot    []byte // PNG picture of the screen, nil if it could not be taken
}

// Error ...
func (e *TurnTimeoutError) Error() string {
	if e.EngineMessage == "" {
		return "turn generation timed out"
	}
	return "turn generation timed out, stars! says: " + e.EngineMessage
}

// Unwrap ...
func (e *TurnTimeoutError) Unwrap() error { return wine.ErrTimeout }

// newTurnAttempt describes the result of a turn generation.
func newTurnAttempt(orders string, err error) types.TurnAttempt {
	attempt := types.TurnAttempt{Orders: orders, Result: types.TurnAttemptPassing}
	if err == nil {
		return attempt
	}
	attempt.Result = types.TurnAttemptBlocking
	var timeout *TurnTimeoutError
	var refused *TurnRefusedError
	switch {
	case errors.As(err, &timeout):
		attempt.EngineMessage = timeout.EngineMessage
		attempt.Screenshot = B64Encode(timeout.Screenshot)
	case errors.As(err, &refused) && refused.EngineMessage != "":
		attempt.EngineMessage = refused.EngineMessage
	default:
		attempt.Error = err.Error()
	}
	return attempt
}

// diagnoseTurn finds which orders prevent stars! from generating a turn. It tries
// without any orders, then with the orders of each player alone. This takes as long
// as the timeout for each blocking player and a few seconds for the others.
func (r *Runner) diagnoseTurn(ctx context.Context, gameFiles *GameFiles) ([]types.TurnAttempt, error) {
	try := func(orders string, orderFiles [][]byte) (types.TurnAttempt, error) {
		if err := ctx.Err(); err != nil {
			return types.TurnAttempt{}, err
		}
		return newTurnAttempt(orders, r.tryTurn(ctx, gameFiles, orderFiles)), nil
	}

	attempt, err := try(types.TurnAttemptNoOrders, nil)
	if err != nil {
		return nil, err
	}
	attempts := []types.TurnAttempt{attempt}
	if attempt.Result == types.TurnAttemptBlocking {
		// the game has a problem without any orders: players cannot be told apart
		return attempts, nil
	}
	for i, order := range gameFiles.Orders {
		if len(order) == 0 {
			continue
		}
		onlyOne := make([][]byte, len(gameFiles.Orders))
		onlyOne[i] = order
		attempt, err := try(types.TurnAttemptOnePlayer, onlyOne)
		if err != nil {
			return nil, err
		}
		playerOrder := int64(i)
		attempt.PlayerOrder = &playerOrder
		attempts = append(attempts, attempt)
	}
	return attempts, nil
}

// tryTurn generates a turn with the given orders in a temporary directory and
// forgets the result.
func (r *Runner) tryTurn(ctx context.Context, gameFiles *GameFiles, orderFiles [][]byte) error {
	dir, err := os.MkdirTemp(r.SaveDir, "try")
	if err != nil {
		return err
	}
	defer func() {
		if err := os.RemoveAll(dir); err != nil {
			r.log.Err(err).Str("dir", dir).Msg("failed to remove temporary game directory")
		}
	}()
	name := filepath.Base(dir)
	if err := errors.Join(
		os.Chmod(dir, 0770), // #nosec G302 -- like the session dirs: wine needs the group access
		r.saveOrderFilesToSessionDir(name, orderFiles),
		r.saveUniverseFileToSessionDir(name, gameFiles.Universe),
		r.saveHostFileToSessionDir(name, gameFiles.HostFile),
	); err != nil {
		return err
	}
	if err := r.newTurn(ctx, name); err != nil {
		return err
	}

	// stars! does not tell when it fails: look at the result
	before, err := hs.FileData(gameFiles.HostFile).FileHeader()
	if err != nil {
		return err
	}
	content, err := os.ReadFile(filepath.Join(dir, hostBaseFilename)) // #nosec G304 -- path from internal config
	if err != nil {
		return err
	}
	after, err := hs.FileData(content).FileHeader()
	if err != nil {
		return err
	}
	if after.Year() != before.Year()+1 {
		return errors.New("stars! did not generate the turn")
	}
	return nil
}

// reportFailure looks for the reason of a turn failure, stores it for the managers
// of the session and notifies them.
func (g *TurnGenerator) reportFailure(ctx context.Context, sessionID string, year int, failure error) error {
	g.log.Info().Str("sessionID", sessionID).Int("year", year).Msg("looking for the orders blocking the turn")
	gameFiles, nicknames, err := g.turnToDiagnose(ctx, sessionID, year)
	if err != nil {
		return err
	}
	attempts := []types.TurnAttempt{newTurnAttempt(types.TurnAttemptAllOrders, failure)}
	more, err := g.runner.diagnoseTurn(ctx, gameFiles)
	if err != nil {
		return err
	}
	attempts = append(attempts, more...)
	var blocking []int64
	for i, attempt := range attempts {
		if attempt.PlayerOrder == nil {
			continue
		}
		attempts[i].Nickname = nicknames[*attempt.PlayerOrder]
		if attempt.Result == types.TurnAttemptBlocking {
			blocking = append(blocking, *attempt.PlayerOrder)
		}
	}
	summary := summarizeFailure(year, attempts)
	g.log.Warn().Str("sessionID", sessionID).Int("year", year).Msg(summary)

	if err := g.saveFailure(ctx, sessionID, year, summary, attempts); err != nil {
		return err
	}
	if g.notifyService == nil {
		return nil
	}
	return g.notifyService.PublishTurnFailure(sessionID, int64(year), summary, blocking)
}

// turnToDiagnose returns the files of a turn and the nicknames by player order.
func (g *TurnGenerator) turnToDiagnose(ctx context.Context, sessionID string, year int) (*GameFiles, map[int64]string, error) {
	tx, err := database.Begin(ctx, g.db)
	if err != nil {
		return nil, nil, err
	}
	defer tx.RollbackIfOpened(*g.log)
	sqlH := database.NewSQLHelper(ctx, tx, *g.log)

	var sessionFiles models.SessionFilesDB
	if err := sqlH.Get(&sessionFiles, sessionFilesQueryByYear(sessionID, year)); err != nil {
		return nil, nil, err
	}
	gameFiles, err := NewGameFilesFromSessionFiles(sessionFiles.SessionFiles)
	if err != nil {
		return nil, nil, err
	}

	spr := models.Schema.SessionPlayerRaceDB.As("spr")
	u := models.Schema.UserProfileDB.As("u")
	var players []struct {
		PlayerOrder int64  `db:"player_order"`
		Nickname    string `db:"nickname"`
	}
	if err := sqlH.Select(&players, database.SQ.Select().
		Column(spr.PlayerOrder.Sql()).
		Column(u.Nickname.Sql()).
		From(spr.Sql()).
		Join(spr.UserProfileID.Join(u.ID).Sql()).
		Where(sq.Eq{spr.SessionID.Sql(): sessionID, spr.IsBot.Sql(): false}),
	); err != nil {
		return nil, nil, err
	}
	nicknames := make(map[int64]string, len(players))
	for _, p := range players {
		nicknames[p.PlayerOrder] = p.Nickname
	}
	return gameFiles, nicknames, nil
}

// saveFailure stores a report, in place of the previous one for the same turn.
func (g *TurnGenerator) saveFailure(ctx context.Context, sessionID string, year int, summary string, attempts []types.TurnAttempt) error {
	id, err := uuid.V4()
	if err != nil {
		return err
	}
	tx, err := database.Begin(ctx, g.db)
	if err != nil {
		return err
	}
	defer tx.RollbackIfOpened(*g.log)
	sqlH := database.NewSQLHelper(ctx, tx, *g.log)

	if _, err := sqlH.Exec(database.SQ.Delete(models.TurnFailureDBTable).Where(sq.Eq{
		models.TurnFailureDBSessionIDColumn: sessionID,
		models.TurnFailureDBYearColumn:      year,
	})); err != nil {
		return err
	}
	if _, err := sqlH.Insert(&models.TurnFailureDB{TurnFailure: models.TurnFailure{
		ID:        id.String(),
		SessionID: sessionID,
		Year:      int64(year),
		CreatedAt: strfmt.DateTime(time.Now()),
		Summary:   summary,
		Attempts:  attempts,
	}}); err != nil {
		return err
	}
	return tx.Commit()
}

// summarizeFailure tells in one sentence which players block the turn.
func summarizeFailure(year int, attempts []types.TurnAttempt) string {
	var blocking, passing []string
	gameBlocks := false
	for _, a := range attempts {
		switch {
		case a.Orders == types.TurnAttemptNoOrders:
			gameBlocks = a.Result == types.TurnAttemptBlocking
		case a.PlayerOrder == nil:
			continue
		case a.Result == types.TurnAttemptBlocking:
			blocking = append(blocking, playerName(a))
		default:
			passing = append(passing, playerName(a))
		}
	}
	start := fmt.Sprintf("The orders of year %d could not be used", year)
	switch {
	case gameBlocks:
		return start + ": stars! fails even without any orders, so no player is responsible."
	case len(blocking) == 0:
		return start + ": the orders of each player pass alone, they only block together or the problem was temporary."
	}
	summary := start + ". Blocking: " + strings.Join(blocking, ", ") + "."
	if len(passing) > 0 {
		summary += " Passing: " + strings.Join(passing, ", ") + "."
	}
	return summary
}

// playerName returns the name of a player, numbered like the files of the game.
func playerName(a types.TurnAttempt) string {
	return fmt.Sprintf("%s (player %d)", a.Nickname, *a.PlayerOrder+1)
}
