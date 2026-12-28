package stars

import _ "embed"

//go:embed resources/stars26jrc4.exe
var starsBin []byte

// GetStarsExecutable returns the original game, for the players who want to use it.
// Neper itself never runs it.
func GetStarsExecutable() []byte {
	return starsBin
}
