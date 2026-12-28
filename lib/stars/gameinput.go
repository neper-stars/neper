package stars

import (
	"bytes"
	_ "embed"
	"fmt"
	"text/template"

	"github.com/rs/zerolog"

	"github.com/neper-stars/neper/models"
)

const universeBaseFilename = "game.xy"
const hostBaseFilename = "game.hst"
const turnBaseFilename = "game.m"
const orderBaseFilename = "game.x"

func must(err error) {
	if err != nil {
		panic(err)
	}
}

// NewGameInput describes a new game. Its files are in the directory of the session, where stars-host runs.
func NewGameInput(log *zerolog.Logger, sessionName string, r models.Ruleset, p []models.SessionPlayerRace) *GameInput {
	g := GameInput{
		log:              log,
		SessionName:      sessionName,
		NumberOfPlayers:  len(p),
		RuleSet:          r,
		Players:          p,
		UniverseFilename: universeBaseFilename,
	}
	g.computeRaces()
	return &g
}

type GameInput struct {
	log              *zerolog.Logger
	SessionName      string
	NumberOfPlayers  int
	RuleSet          models.Ruleset
	Players          []models.SessionPlayerRace
	Races            []string
	UniverseFilename string
}

func (g *GameInput) computeRaces() {
	for _, p := range g.Players {
		if p.IsBot {
			g.Races = append(g.Races, g.botLine(p))
		} else {
			g.Races = append(g.Races, g.playerLine(p))
		}
	}
}

func (g *GameInput) botLine(pr models.SessionPlayerRace) string {
	return fmt.Sprintf("# %s %d", pr.RaceID, *pr.BotLevel)
}

func (g *GameInput) playerLine(pr models.SessionPlayerRace) string {
	return fmt.Sprintf("game.r%d", pr.PlayerOrder+1)
}

func (g *GameInput) Content() (*bytes.Buffer, error) {
	tmpl := GameInputTmpl()
	w := new(bytes.Buffer)
	if err := tmpl.Execute(w, g); err != nil {
		g.log.Err(err).Msg("failed to render gameinput template")
		return nil, err
	}
	return w, nil
}

func GameInputTmpl() *template.Template {
	tmpl, err := template.New("gameinput").Funcs(template.FuncMap{
		"starsbool": func(b bool) string {
			if b {
				return "1"
			}
			return "0"
		},
	}).Parse(gameInput)
	must(err)
	return tmpl
}

//go:embed resources/gameinput.tmpl
var gameInput string
