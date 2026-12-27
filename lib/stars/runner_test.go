package stars

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"orus.io/orus-io/go-orusapi/testutils"

	neper "github.com/neper-stars/neper/lib"
	"github.com/neper-stars/neper/models"
)

func GetTestRaces(t *testing.T) []models.Race {
	t.Helper()
	var races []models.Race
	hobbits, _, err := neper.RaceFromFile("fixtures/hobbits.r1", neper.RaceFileOptions{})
	require.NoError(t, err)
	hobbits.ID = "hobbitsID"
	races = append(races, *hobbits)

	halflings, _, err := neper.RaceFromFile("fixtures/halflings.r1", neper.RaceFileOptions{})
	require.NoError(t, err)
	halflings.ID = "halflingsID"
	races = append(races, *halflings)
	return races
}

func TestRunner(t *testing.T) {
	log := testutils.GetLogger(t)
	gi := testGameInput(t, log)

	ctx := context.Background()

	runner := GetTestStarsRunner(t, &log)

	sessionID := "shireID"
	gameFiles, err := runner.NewGame(ctx, &log, sessionID, gi, testPlayers(t), GetTestRaces(t))
	require.NoError(t, err)
	// 3 players: 2 human + 1 bot, all get turn files
	require.Equal(t, 3, len(gameFiles.Turns))
}

// Without this setting wine waits 2 seconds after each turn.
func TestRunnerIgnoresTheWindowManager(t *testing.T) {
	log := testutils.GetLogger(t)
	runner := GetTestStarsRunner(t, &log)
	if runner.Native() {
		t.Skip("stars-host does not need wine")
	}

	registry, err := os.ReadFile(filepath.Join(runner.Prefix().Path(), "user.reg"))
	require.NoError(t, err)
	_, section, found := strings.Cut(string(registry), `[Software\\Wine\\AppDefaults\\winevdm.exe\\X11 Driver]`)
	require.True(t, found)
	section, _, _ = strings.Cut(section, "\n[")
	require.Contains(t, section, `"Managed"="N"`)
}
