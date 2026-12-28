package stars

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/neper-stars/stars-modernclient/engine/game"
	"github.com/neper-stars/stars-modernclient/engine/legacy"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"orus.io/orus-io/go-orusapi/testutils"
)

// fakeHost returns a runner whose stars-host is a script
func fakeHost(t *testing.T, script string) (*Runner, *GameFiles) {
	t.Helper()
	log := testutils.GetLogger(t)
	dir := t.TempDir()
	program := filepath.Join(dir, "stars-host")
	require.NoError(t, os.WriteFile(program, []byte("#!/bin/sh\n"+script), 0700)) //nolint:gosec // a program of this test
	runner, err := NewRunner(&log, &RunnerOptions{
		StarsHost: program, SaveDir: filepath.Join(dir, "saves"), StarsHostTimeout: 1,
	})
	require.NoError(t, err)
	host, err := os.ReadFile("../../restapi/handlers/fixtures/merryvsgollum/Game.hst")
	require.NoError(t, err)
	return runner, &GameFiles{HostFile: host, Universe: []byte("map")}
}

func TestHostTurnFailures(t *testing.T) {
	ctx := context.Background()
	t.Run("nothing happens", func(t *testing.T) {
		runner, files := fakeHost(t, "echo 'stars-host: no map' >&2\nexit 0")
		_, err := runner.GenTurn(ctx, runner.log, "session", files, nil)
		var refused *TurnRefusedError
		require.ErrorAs(t, err, &refused)
		assert.Equal(t, "no map", refused.EngineMessage)
	})
	t.Run("the year does not change", func(t *testing.T) {
		runner, files := fakeHost(t, "exit 1")
		_, err := runner.GenTurn(ctx, runner.log, "session", files, nil)
		var refused *TurnRefusedError
		require.ErrorAs(t, err, &refused)
	})
	t.Run("crash", func(t *testing.T) {
		runner, files := fakeHost(t, "kill -SEGV $$")
		_, err := runner.GenTurn(ctx, runner.log, "session", files, nil)
		var refused *TurnRefusedError
		require.ErrorAs(t, err, &refused)
	})
	t.Run("never ends", func(t *testing.T) {
		runner, files := fakeHost(t, "exec sleep 60")
		_, err := runner.GenTurn(ctx, runner.log, "session", files, nil)
		var timeout *TurnTimeoutError
		require.ErrorAs(t, err, &timeout)
	})
	t.Run("not a program", func(t *testing.T) {
		runner, _ := fakeHost(t, "exit 3")
		assert.Error(t, runner.Init())
		assert.False(t, runner.IsReady())
	})
	t.Run("in the PATH", func(t *testing.T) {
		runner, _ := fakeHost(t, "echo 1.0")
		t.Setenv("PATH", filepath.Dir(runner.starsHost))
		runner.starsHost = "stars-host"
		require.NoError(t, runner.Init())
		assert.True(t, runner.IsReady())
	})
}

func TestHostGame(t *testing.T) {
	log := testutils.GetLogger(t)
	ctx := context.Background()
	runner := GetTestStarsRunner(t, &log)
	const sessionID = "shireID"
	files, err := runner.NewGame(ctx, &log, sessionID, testGameInput(t, log), testPlayers(t), GetTestRaces(t))
	require.NoError(t, err)
	require.Len(t, files.Turns, 3)
	first, err := legacy.Load(files.Universe, files.Turns[1], nil)
	require.NoError(t, err)
	assert.Equal(t, 2400, first.Year)
	assert.Equal(t, 1, first.Player)

	orders, err := legacy.Compile(files.Universe, files.Turns[1], []game.Order{
		{Research: &game.Research{Percent: 33, Current: game.Weapons, Next: game.SameField}},
	})
	require.NoError(t, err)
	files.Orders = [][]byte{nil, orders, nil}
	next, err := runner.GenTurn(ctx, &log, sessionID, files, testPlayers(t))
	require.NoError(t, err)
	for player, turn := range next.Turns {
		state, err := legacy.Load(next.Universe, turn, nil)
		require.NoError(t, err)
		assert.Equal(t, 2401, state.Year)
		assert.Equal(t, player, state.Player)
		if player == 1 {
			assert.Equal(t, 33, state.Research.Percent)
		}
	}

	attempts, err := runner.diagnoseTurn(ctx, &GameFiles{HostFile: files.HostFile, Universe: files.Universe, Orders: files.Orders})
	require.NoError(t, err)
	assert.Len(t, attempts, 2, "without orders, then with those of one player")
}
