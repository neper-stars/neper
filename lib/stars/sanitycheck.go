package stars

import (
	"errors"

	"github.com/neper-stars/houston/orders"

	errs "github.com/neper-stars/neper/lib/errors"
)

// SubmittedOrders is what the sanity checks know about orders sent by a player.
type SubmittedOrders struct {
	OrderFile []byte // the .xN file sent by the player
	TurnFile  []byte // the .mN file this player had for the same turn
}

// sanityChecks are run on all orders before accepting them, because a single bad
// file prevents everyone from getting the next turn. Add new checks here, or in
// orders.Check of houston when they are about the content of the file.
//
// Checks return an error matching errs.ErrInvalid to refuse the orders, with a
// message for the player. Any other error means that the check could not be done.
var sanityChecks = []func(SubmittedOrders) error{
	checkOrderFile,
}

// SanityCheckOrders runs all sanity checks on the orders sent by a player.
func SanityCheckOrders(submitted SubmittedOrders) error {
	for _, check := range sanityChecks {
		if err := check(submitted); err != nil {
			return err
		}
	}
	return nil
}

// checkOrderFile looks for orders known to block stars!
func checkOrderFile(submitted SubmittedOrders) error {
	err := orders.Check(submitted.OrderFile, submitted.TurnFile)
	if errors.Is(err, orders.ErrInvalidOrder) {
		return errs.NewErrInvalidSomething("these orders would block the turn of all players: " + err.Error())
	}
	return err
}
