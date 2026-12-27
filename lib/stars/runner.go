package stars

import (
	"bytes"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/go-cmd/cmd"
	"github.com/mitchellh/go-homedir"
	"github.com/rs/zerolog"

	"github.com/neper-stars/neper/lib/wine"
)

const (
	xvfb                     = "Xvfb"
	saveDirDriveLetter       = "s:"
	executableDirDriveLetter = "x:"
	starsExecutableName      = "stars.exe"
	starsININame             = "Stars.ini"

	// wineScreenKey is where wine keeps the screen settings of 16-bit programs
	wineScreenKey = `HKCU\Software\Wine\AppDefaults\winevdm.exe\X11 Driver`
)

type RunnerOptions struct {
	StarsHost          string `long:"stars-host" env:"STARS_HOST" ini-name:"stars_host" description:"path of stars-host, that makes the games without wine nor stars.exe. Players can then give their orders with the client of this server"`
	ExecutableDir      string `long:"stars-executable-dir" env:"STARS_EXECUTABLE_DIR" ini-name:"stars_executable_dir" description:"directory that will be used to put stars.exe" default:"~/.local/share/neper/stars"`
	SaveDir            string `long:"stars-save-dir" env:"STARS_SAVE_DIR" ini-name:"stars_save_dir" description:"directory that will be used as a base to create all savegame dirs" default:"~/.local/share/neper/saves"`
	WinePrefix         string `long:"wine-prefix" env:"WINE_PREFIX" ini-name:"wine_prefix" description:"wine prefix to use for running wine apps" default:"~/.wine"`
	CommandsTimeout    int    `long:"wine-commands-timeout" env:"WINE_COMMANDS_TIMEOUT" ini-name:"wine_commands_timeout" description:"time in seconds after which the wine process, or stars-host, is considered unresponsive and killed" default:"30"`
	DisplayNumber      int    `long:"display" env:"DISPLAY" ini-name:"display" description:"the display number to provide for wine commands" default:"99"`
	PreserveSaveFiles  bool   `long:"preserve-save-files" env:"PRESERVE_SAVE_FILES" ini-name:"preserve_save_files" description:"preserve session save files on disk for debugging (do not cleanup after game creation/turn generation)"`
	StripRacePasswords bool   `long:"strip-race-passwords" env:"STRIP_RACE_PASSWORDS" ini-name:"strip_race_passwords" description:"strip passwords from race files when uploaded and before game creation"`
	FixRaceFiles       bool   `long:"fix-race-files" env:"FIX_RACE_FILES" ini-name:"fix_race_files" description:"automatically repair corrupted race files when uploaded (fixes checksum issues from different Stars! installations)"`
}

// NewRunnerOptions ...
func NewRunnerOptions() *RunnerOptions {
	options := RunnerOptions{}
	return &options
}

type Runner struct {
	starsHost          string // see Native, empty to use stars.exe with wine
	nativeTimeout      time.Duration
	log                *zerolog.Logger
	ExecutableDir      string // will be mapped to x: for executables
	SaveDir            string // will be mapped to s: for saves
	DisplayNumber      int
	preserveSaveFiles  bool         // if true, don't cleanup session directories after operations
	stripRacePasswords bool         // if true, strip passwords from race files
	fixRaceFiles       bool         // if true, repair corrupted race files
	prefix             *wine.Prefix // wine prefix manager
	xvfbProcess        *cmd.Cmd     // the xvfbProcess we launch at startup
	xvfbStatusChan     <-chan cmd.Status
	screenDir          string // where Xvfb keeps the content of its screen, see Screenshot
	initialized        bool   // true after Init() completes successfully
}

func expand(input string) (string, error) {
	expandedInput, err := homedir.Expand(input)
	if err != nil {
		return "", err
	}
	return filepath.Abs(expandedInput)
}

func NewRunner(log *zerolog.Logger, opts *RunnerOptions) (*Runner, error) {
	absExecutableDir, err := expand(opts.ExecutableDir)
	if err != nil {
		return nil, err
	}
	absSaveDir, err := expand(opts.SaveDir)
	if err != nil {
		return nil, err
	}

	display := fmt.Sprintf(":%d", opts.DisplayNumber)
	prefix, err := wine.NewPrefix(log, wine.PrefixOptions{
		PrefixPath:      opts.WinePrefix,
		CommandsTimeout: time.Duration(opts.CommandsTimeout) * time.Second,
		Display:         display,
	})
	if err != nil {
		return nil, err
	}

	starsHost := ""
	if opts.StarsHost != "" {
		// it runs in the directory of each session
		if starsHost, err = expand(opts.StarsHost); err != nil {
			return nil, err
		}
	}

	return &Runner{
		log:                log,
		starsHost:          starsHost,
		nativeTimeout:      time.Duration(opts.CommandsTimeout) * time.Second,
		ExecutableDir:      absExecutableDir,
		SaveDir:            absSaveDir,
		DisplayNumber:      opts.DisplayNumber,
		preserveSaveFiles:  opts.PreserveSaveFiles,
		stripRacePasswords: opts.StripRacePasswords,
		fixRaceFiles:       opts.FixRaceFiles,
		prefix:             prefix,
	}, nil
}

func (r *Runner) displayName() string {
	return fmt.Sprintf(":%d", r.DisplayNumber)
}

func (r *Runner) Init() error {
	if r.Native() {
		if err := r.initNative(); err != nil {
			return err
		}
		r.initialized = true
		return nil
	}
	if err := r.preChecks(); err != nil {
		return err
	}
	if err := r.initialize(); err != nil {
		return err
	}
	if err := r.checks(); err != nil {
		return err
	}
	r.initialized = true
	return nil
}

// IsReady returns true if the runner has been successfully initialized
func (r *Runner) IsReady() bool {
	return r.initialized
}

// IsXvfbRunning returns true if the Xvfb process is still running
func (r *Runner) IsXvfbRunning() bool {
	if r == nil || r.xvfbProcess == nil {
		return false
	}
	status := r.xvfbProcess.Status()
	// PID > 0 and no exit time means still running
	return status.PID > 0 && status.StopTs == 0
}

func (r *Runner) initialize() error {
	screenDir, err := os.MkdirTemp("", "neper-screen-")
	if err != nil {
		r.log.Err(err).Msg("failed to create the directory of the virtual screen")
		return err
	}
	r.screenDir = screenDir
	// we don't need a big screen...
	xvfbArgs := []string{r.displayName(), "-screen", "0", "1024x768x16", "-fbdir", screenDir}
	r.xvfbProcess = cmd.NewCmd(xvfb, xvfbArgs...)
	r.log.Debug().Msg("starting Xvfb virtual X server... giving it 3 seconds")
	r.xvfbStatusChan = r.xvfbProcess.Start()
	wait := time.After(3 * time.Second)
	<-wait
	if r.xvfbProcess.Status().PID != 0 {
		r.log.Debug().
			Int("PID", r.xvfbProcess.Status().PID).
			Msg("started Xvfb")
		return nil
	}
	r.log.Error().Msg("runner initialize: failed to start Xvfb, timed-out")
	return errors.New("failed to start Xvfb, timed-out")
}

func (r *Runner) Shutdown() {
	if r == nil || r.xvfbProcess == nil {
		return
	}
	defer func() {
		if err := os.RemoveAll(r.screenDir); err != nil {
			r.log.Err(err).Msg("failed to remove the directory of the virtual screen")
		}
	}()
	pid := r.xvfbProcess.Status().PID
	r.log.Debug().Msg("shutting down Xvfb server")
	if err := r.xvfbProcess.Stop(); err != nil {
		r.log.Err(err).Msg("failed to shutdown Xvfb process")
	}
	timeout := time.After(3 * time.Second)
	var gotStatus cmd.Status
	select {
	case gotStatus = <-r.xvfbStatusChan:
	case <-timeout:
		r.log.Error().Msg("error waiting for Xvfb to stop")
		return
	}
	if gotStatus.StopTs > 0 {
		r.log.Debug().Int("PID", pid).Msg("Xvfb server down")
		return
	}
	r.log.Warn().Msg("Xvfb server may not have shutdown properly, please inspect")
}

// preChecks are specific checks that need to be OK before running initialize
func (r *Runner) preChecks() error {
	if err := wine.CheckExecutable(xvfb, true); err != nil {
		r.log.Err(err).Msg("Xvfb not found in your PATH or neper has no right to execute it.")
		return err
	}
	return nil
}

func (r *Runner) checks() error {
	if err := wine.CheckWine(); err != nil {
		r.log.Err(err).Msg("wine not found in your PATH or neper has no right to execute it.")
		return err
	}
	if err := r.prefix.EnsurePrefix(); err != nil {
		r.log.Err(err).Msg("wineprefix directory not properly configured")
		return err
	}
	// we have a special Stars.ini file with a valid serial number entered.
	// this would not work with anyone trying to use it to play
	// as the stars.exe will try to determine if the environment has changed since the
	// serial has been entered (like if you changed screen resolution)
	// but this is sufficient for a turn generation command because in this case it does
	// not verify if env has changed.
	// BUT unfortunately stars will still need a valid serial being set in the interface
	// at least once to get the GlobalSettings line of its ini file.
	// once this is done (storing your serial alongside some environment elements like
	// the screen resolution) you can generate turns
	if err := r.ensureStarsINI(); err != nil {
		r.log.Err(err).Msg("Stars.ini file could not be created in the windows directory")
		return err
	}
	r.ignoreWindowManager()
	if err := r.ensureDriveLetters(); err != nil {
		r.log.Err(err).Msg("could not setup required drive letters for wine")
		return err
	}
	if err := r.ensureStars(); err != nil {
		r.log.Err(err).Msg("stars could not be setup in its directory")
		return err
	}
	if err := r.ensureSaveDir(); err != nil {
		r.log.Err(err).Msg("savedir could not be setup")
		return err
	}
	return nil
}

// ignoreWindowManager tells wine that no window manager takes care of the windows of
// stars!. There is none on our virtual screen, and without this wine waits 2 seconds
// for its answer each time stars! closes its window, so for every turn.
//
// The setting is only for winevdm.exe, which runs the 16-bit programs: the prefix may
// also be used by other programs, on a real screen.
func (r *Runner) ignoreWindowManager() {
	stdOut, stdErr, err := r.prefix.RunWine("reg", "add", wineScreenKey, "/v", "Managed", "/d", "N", "/f")
	r.prefix.KillWineserver() // this also writes the registry on disk
	if err != nil {
		// turns are slower, but they work
		r.log.Warn().Err(err).
			Str("stdOut", strings.Join(stdOut, " ")).
			Str("stdErr", strings.Join(stdErr, " ")).
			Msg("failed to change the wine settings, turns will take 2 more seconds")
	}
}

func (r *Runner) ensureDriveLetters() error {
	r.log.Debug().Str("letter", saveDirDriveLetter).Str("actualDir", r.SaveDir).Msg("checking drive letter")
	if err := r.prefix.EnsureDriveLetter(saveDirDriveLetter, r.SaveDir); err != nil {
		r.log.Err(err).Str("letter", saveDirDriveLetter).Msg("failed")
		return err
	}
	r.log.Debug().Str("letter", executableDirDriveLetter).Str("actualDir", r.ExecutableDir).Msg("checking drive letter")
	if err := r.prefix.EnsureDriveLetter(executableDirDriveLetter, r.ExecutableDir); err != nil {
		r.log.Err(err).Str("letter", executableDirDriveLetter).Msg("failed")
		return err
	}
	return nil
}

//go:embed resources/stars26jrc4.exe
var starsBin []byte

//go:embed resources/Stars.ini
var starsINI []byte

// GetStarsExecutable returns the embedded stars.exe binary
func GetStarsExecutable() []byte {
	return starsBin
}

func (r *Runner) ensureSaveDir() error {
	if err := os.MkdirAll(r.SaveDir, 0770); err != nil { // #nosec G301 -- dir needs group write for wine
		return err
	}
	return nil
}

func (r *Runner) ensureStarsINI() error {
	starsINIFilePath := filepath.Join(r.prefix.WindowsDir(), starsININame)
	// Use O_TRUNC to ensure we overwrite any existing content completely
	targetStarsINI, err := os.OpenFile(starsINIFilePath, os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0660)
	if err != nil {
		return err
	}
	defer func() {
		if err := targetStarsINI.Close(); err != nil {
			r.log.Err(err).Msg("failed to close Stars.ini after writing to it")
		}
	}()
	starsReader := bytes.NewReader(starsINI)
	_, err = io.Copy(targetStarsINI, starsReader)
	if err != nil {
		r.log.Err(err).Msg("failed to write into Stars.ini")
		return err
	}
	return nil
}

func (r *Runner) ensureStars() error {
	if err := os.MkdirAll(r.ExecutableDir, 0770); err != nil {
		return err
	}
	starsFilePath := filepath.Join(r.ExecutableDir, starsExecutableName)
	_, err := os.Stat(starsFilePath)
	if errors.Is(err, os.ErrNotExist) {
		targetStars, err := os.OpenFile(starsFilePath, os.O_RDWR|os.O_CREATE, 0660)
		if err != nil {
			return err
		}
		defer func() {
			if err := targetStars.Close(); err != nil {
				r.log.Err(err).Msg("failed to close stars.exe after writing to it")
			}
		}()
		starsReader := bytes.NewReader(starsBin)
		_, err2 := io.Copy(targetStars, starsReader)
		if err2 != nil {
			r.log.Err(err2).Msg("failed to write into stars.exe")
			return err2
		}
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// Prefix returns the wine prefix manager for running wine commands
func (r *Runner) Prefix() *wine.Prefix {
	return r.prefix
}

// CleanupSessionDir removes the session directory and all its contents.
// This should be called after successfully saving game files to the database.
// If preserveSaveFiles is enabled, the directory is kept for debugging purposes.
func (r *Runner) CleanupSessionDir(sessionID string) error {
	sessionDir := r.localSessionSaveDir(sessionID)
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

// SessionDir returns the path to the session directory for testing purposes.
func (r *Runner) SessionDir(sessionID string) string {
	return r.localSessionSaveDir(sessionID)
}

// StripRacePasswords returns whether race password stripping is enabled.
func (r *Runner) StripRacePasswords() bool {
	return r.stripRacePasswords
}

// FixRaceFiles returns whether automatic race file repair is enabled.
func (r *Runner) FixRaceFiles() bool {
	return r.fixRaceFiles
}
