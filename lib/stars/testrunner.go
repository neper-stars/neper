package stars

import (
	"os"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

// MockRunnerOptions configures a mock runner for unit tests that don't need stars-host.
type MockRunnerOptions struct {
	StripRacePasswords bool
	FixRaceFiles       bool
}

// NewMockRunner creates a minimal Runner for unit tests.
// It only sets the flags needed for race file processing.
func NewMockRunner(opts MockRunnerOptions) *Runner {
	return &Runner{
		stripRacePasswords: opts.StripRacePasswords,
		fixRaceFiles:       opts.FixRaceFiles,
	}
}

// GetTestStarsRunner is the easiest way to get a runner for testing.
// It needs stars-host: its path in STARS_HOST, or in the PATH. `mise run test` fetches it.
// Its directory is removed after the test.
func GetTestStarsRunner(t *testing.T, log *zerolog.Logger) *Runner {
	t.Helper()
	return GetTestStarsRunnerWithAutoDelete(t, log, true)
}

// GetTestStarsRunnerWithAutoDelete is like GetTestStarsRunner but allows
// to keep its directory after the test, for debugging.
func GetTestStarsRunnerWithAutoDelete(t *testing.T, log *zerolog.Logger, autoDelete bool) *Runner {
	t.Helper()
	program := os.Getenv("STARS_HOST")
	if program == "" {
		program = "stars-host"
	}
	// not t.TempDir: a turn that is still running when the test ends must not make it fail
	saveDir, err := os.MkdirTemp("", "neper-test-saves-") //nolint:usetesting // see above
	require.NoError(t, err)
	if autoDelete {
		t.Cleanup(func() { _ = os.RemoveAll(saveDir) })
	} else {
		t.Logf("the files of the games stay in %s", saveDir)
	}
	runner, err := NewRunner(log, &RunnerOptions{StarsHost: program, StarsHostTimeout: 60, SaveDir: saveDir})
	require.NoError(t, err, "failed to create runner")
	require.NoError(t, runner.Init(), "failed to initialize runner: use `mise run test`, or set STARS_HOST")
	return runner
}
