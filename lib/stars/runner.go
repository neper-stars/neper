package stars

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/mitchellh/go-homedir"
	"github.com/rs/zerolog"
)

type RunnerOptions struct {
	StarsHost          string `long:"stars-host" env:"STARS_HOST" ini-name:"stars_host" description:"stars-host, the program that makes the games and the turns: its path, or its name when it is in the PATH" default:"stars-host"`
	StarsHostTimeout   int    `long:"stars-host-timeout" env:"STARS_HOST_TIMEOUT" ini-name:"stars_host_timeout" description:"time in seconds after which stars-host is considered unresponsive and killed" default:"30"`
	SaveDir            string `long:"stars-save-dir" env:"STARS_SAVE_DIR" ini-name:"stars_save_dir" description:"directory that will be used as a base to create all savegame dirs" default:"~/.local/share/neper/saves"`
	PreserveSaveFiles  bool   `long:"preserve-save-files" env:"PRESERVE_SAVE_FILES" ini-name:"preserve_save_files" description:"preserve session save files on disk for debugging (do not cleanup after game creation/turn generation)"`
	StripRacePasswords bool   `long:"strip-race-passwords" env:"STRIP_RACE_PASSWORDS" ini-name:"strip_race_passwords" description:"strip passwords from race files when uploaded and before game creation"`
	FixRaceFiles       bool   `long:"fix-race-files" env:"FIX_RACE_FILES" ini-name:"fix_race_files" description:"automatically repair corrupted race files when uploaded (fixes checksum issues from different Stars! installations)"`
}

// NewRunnerOptions ...
func NewRunnerOptions() *RunnerOptions {
	options := RunnerOptions{}
	return &options
}

// Runner makes the games and the turns with stars-host
type Runner struct {
	log                *zerolog.Logger
	starsHost          string
	timeout            time.Duration
	SaveDir            string // has a directory for each session
	preserveSaveFiles  bool   // if true, don't cleanup session directories after operations
	stripRacePasswords bool   // if true, strip passwords from race files
	fixRaceFiles       bool   // if true, repair corrupted race files
	initialized        bool   // true after Init() completes successfully
}

func expand(input string) (string, error) {
	expanded, err := homedir.Expand(input)
	if err != nil {
		return "", err
	}
	return filepath.Abs(expanded)
}

// NewRunner ...
func NewRunner(log *zerolog.Logger, opts *RunnerOptions) (*Runner, error) {
	absSaveDir, err := expand(opts.SaveDir)
	if err != nil {
		return nil, err
	}
	starsHost := opts.StarsHost
	if strings.ContainsRune(starsHost, filepath.Separator) {
		// it runs in the directory of each session
		if starsHost, err = expand(starsHost); err != nil {
			return nil, err
		}
	}
	return &Runner{
		log:                log,
		starsHost:          starsHost,
		timeout:            time.Duration(opts.StarsHostTimeout) * time.Second,
		SaveDir:            absSaveDir,
		preserveSaveFiles:  opts.PreserveSaveFiles,
		stripRacePasswords: opts.StripRacePasswords,
		fixRaceFiles:       opts.FixRaceFiles,
	}, nil
}

// Init checks that stars-host works
func (r *Runner) Init() error {
	ctx, cancel := context.WithTimeout(context.Background(), r.timeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, r.starsHost, "--version").Output() // #nosec G204 -- path from internal config
	if err != nil {
		return fmt.Errorf("no game can be made, cannot run stars-host (%s, see the option --stars-host): %w", r.starsHost, err)
	}
	r.log.Info().Str("version", strings.TrimSpace(string(out))).Msg("games are made by stars-host")
	if err := os.MkdirAll(r.SaveDir, 0750); err != nil {
		return err
	}
	r.initialized = true
	return nil
}

// IsReady returns true if the runner has been successfully initialized
func (r *Runner) IsReady() bool {
	return r.initialized
}

// CleanupSessionDir removes the session directory and all its contents.
// This should be called after successfully saving game files to the database.
// If preserveSaveFiles is enabled, the directory is kept for debugging purposes.
func (r *Runner) CleanupSessionDir(sessionID string) error {
	sessionDir := r.SessionDir(sessionID)
	if r.preserveSaveFiles {
		r.log.Debug().Str("sessionID", sessionID).Str("dir", sessionDir).Msg("preserving session directory for debugging")
		return nil
	}
	if err := os.RemoveAll(sessionDir); err != nil {
		r.log.Err(err).Str("sessionID", sessionID).Str("dir", sessionDir).Msg("failed to cleanup session directory")
		return err
	}
	r.log.Debug().Str("sessionID", sessionID).Str("dir", sessionDir).Msg("cleaned up session directory")
	return nil
}

// SessionDir returns the path to the session directory
func (r *Runner) SessionDir(sessionID string) string {
	return filepath.Join(r.SaveDir, sessionID)
}

// StripRacePasswords returns whether race password stripping is enabled.
func (r *Runner) StripRacePasswords() bool {
	return r.stripRacePasswords
}

// FixRaceFiles returns whether automatic race file repair is enabled.
func (r *Runner) FixRaceFiles() bool {
	return r.fixRaceFiles
}
