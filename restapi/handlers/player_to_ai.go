package handlers

import (
	"github.com/neper-stars/houston/blocks"
	"github.com/neper-stars/houston/lib/tools/playerchanger"
	"github.com/neper-stars/houston/store"
	"orus.io/orus-io/go-orusapi/database"

	errs "github.com/neper-stars/neper/lib/errors"
	"github.com/neper-stars/neper/lib/stars"
	"github.com/neper-stars/neper/models"
)

// playerToAI gives a human player to an AI of the original game. A nil aiType chooses the one that knows their race.
// The caller must have locked these files with lockLastSessionFilesQuery. It returns the kind of AI.
func playerToAI(sqlH database.SQLHelper, files *models.SessionFilesDB, playerOrder int, aiType *store.AIExpertType) (string, error) {
	host, err := stars.B64Decode(files.HostFile)
	if err != nil {
		return "", errs.NewErrInvalidSomething("failed to decode host file: " + err.Error())
	}
	info, err := playerchanger.ReadPlayersFromBytes("game.hst", host)
	if err != nil {
		return "", errs.NewErrInvalidSomething("failed to read player info: " + err.Error())
	}

	humans := 0
	for _, player := range info.Players {
		if player.StatusType == store.PlayerStatusHuman && player.Number != playerOrder {
			humans++
		}
	}
	if humans == 0 {
		return "", errs.NewErrPreconditionFailed("cannot switch the last human player to AI")
	}
	player := info.GetPlayer(playerOrder)
	if player == nil {
		return "", errs.NewErrPreconditionFailed("player not found in game")
	}
	if player.StatusType != store.PlayerStatusHuman {
		return "", errs.NewErrPreconditionFailed("player is already AI or inactive")
	}

	kind := aiForRace(player.Block)
	if aiType != nil {
		kind = *aiType
	}
	changed, _, err := playerchanger.ChangeToAIBytes(host, playerOrder, kind)
	if err != nil {
		return "", errs.NewErrInvalidSomething("failed to switch player to AI: " + err.Error())
	}

	var seat models.SessionPlayerRaceDB
	if err := sqlH.Get(&seat, sessionPlayerRaceByOrderQuery(files.SessionID, playerOrder)); err != nil {
		return "", err
	}
	name := kind.ShortName()
	seat.AIControlType = &name
	if err := sqlH.UpdateColumns(&seat, models.SessionPlayerRaceDBAIControlTypeColumn); err != nil {
		return "", err
	}
	files.HostFile = stars.B64Encode(changed)
	return name, sqlH.UpdateColumns(files, models.SessionFilesDBHostFileColumn)
}

// aiForRace gives the AI made for the primary trait of this race. The original has none for four of them.
func aiForRace(player *blocks.PlayerBlock) store.AIExpertType {
	if player != nil {
		switch player.PRT {
		case blocks.PRTSuperStealth:
			return store.AIExpertSS
		case blocks.PRTInnerStrength:
			return store.AIExpertIS
		case blocks.PRTClaimAdjuster:
			return store.AIExpertCA
		case blocks.PRTPacketPhysics:
			return store.AIExpertPP
		case blocks.PRTAlternateReality:
			return store.AIExpertAR
		}
	}
	return store.AIExpertHE
}
