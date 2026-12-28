package stars

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	hs "github.com/neper-stars/houston"
)

// errTimeout is returned when stars-host was killed because it took too long
var errTimeout = errors.New("command timed out")

// hostTurnGenerated is the exit status of stars-host when it generated a turn. It is
// 0 when it did nothing, like with a missing file, and also after a new game.
const hostTurnGenerated = 1

// TurnRefusedError is returned when stars-host did not generate a turn.
type TurnRefusedError struct {
	EngineMessage string // what it said, if anything
}

// Error ...
func (e *TurnRefusedError) Error() string {
	if e.EngineMessage == "" {
		return "stars-host did not generate the turn"
	}
	return "stars-host did not generate the turn, it says: " + e.EngineMessage
}

// runHost runs stars-host in a session dir. It returns its exit status, and what it
// says about problems.
func (r *Runner) runHost(ctx context.Context, sessionID string, args ...string) (int, string, error) {
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()
	var stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, r.starsHost, args...) // #nosec G204 -- path from internal config, fixed arguments
	cmd.Dir = r.SessionDir(sessionID)
	cmd.Stderr = &stderr
	cmd.WaitDelay = time.Second
	err := cmd.Run()
	message := strings.TrimSpace(strings.ReplaceAll(stderr.String(), "stars-host: ", ""))
	if ctx.Err() != nil {
		return 0, message, errTimeout
	}
	var status *exec.ExitError
	if errors.As(err, &status) && status.Exited() {
		return status.ExitCode(), message, nil
	}
	return 0, message, err
}

// newTurn generates a turn from the files of the session dir
func (r *Runner) newTurn(ctx context.Context, sessionID string) error {
	hostFile := filepath.Join(r.SessionDir(sessionID), hostBaseFilename)
	before, err := fileYear(hostFile)
	if err != nil {
		return err
	}
	status, message, err := r.runHost(ctx, sessionID, "-g", hostBaseFilename)
	log := r.log.With().Str("sessionID", sessionID).Int("status", status).Str("message", message).Logger()
	if err != nil {
		log.Err(err).Msg("failed to run stars-host for a new turn")
		if errors.Is(err, errTimeout) {
			return &TurnTimeoutError{EngineMessage: message}
		}
		// killed by a signal: these orders crash it
		return &TurnRefusedError{EngineMessage: strings.TrimSpace(message + " " + err.Error())}
	}
	after, err := fileYear(hostFile)
	if err != nil {
		return err
	}
	if status != hostTurnGenerated || after != before+1 {
		log.Error().Int("year", after).Msg("stars-host did not generate the turn")
		return &TurnRefusedError{EngineMessage: message}
	}
	if message != "" {
		log.Warn().Msg("stars-host generated a turn and says something")
	}
	return nil
}

// newGame starts a game from the game.def of the session dir
func (r *Runner) newGame(ctx context.Context, sessionID string) error {
	status, message, err := r.runHost(ctx, sessionID, "-a", gameDefName)
	if err != nil {
		return fmt.Errorf("stars-host did not create the game: %w %s", err, message)
	}
	// Its status is the same when it fails
	if _, err := fileYear(filepath.Join(r.SessionDir(sessionID), hostBaseFilename)); err != nil {
		return errors.New("stars-host did not create the game (status " + strconv.Itoa(status) + "): " + message)
	}
	return nil
}

// fileYear returns the year of a file of the game
func fileYear(name string) (int, error) {
	content, err := os.ReadFile(name) // #nosec G304 -- path from internal config
	if err != nil {
		return 0, err
	}
	header, err := hs.FileData(content).FileHeader()
	if err != nil {
		return 0, err
	}
	return header.Year(), nil
}
