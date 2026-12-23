package types

import (
	"context"
	"database/sql/driver"
	"errors"

	"github.com/go-openapi/strfmt"
	"github.com/jackc/pgtype"
)

// Orders used in a TurnAttempt.
const (
	// TurnAttemptAllOrders is the generation that failed, with the orders of all players
	TurnAttemptAllOrders = "all_orders"
	// TurnAttemptNoOrders is a generation without any orders
	TurnAttemptNoOrders = "no_orders"
	// TurnAttemptOnePlayer is a generation with the orders of a single player
	TurnAttemptOnePlayer = "one_player"
)

// Results of a TurnAttempt.
const (
	TurnAttemptPassing  = "passing"
	TurnAttemptBlocking = "blocking"
)

// TurnAttempt tells what happened when generating a turn with some orders.
type TurnAttempt struct {
	// all_orders, no_orders or one_player
	Orders string `json:"orders"`
	// Player giving the orders, only with one_player
	PlayerOrder *int64 `json:"player_order,omitempty"`
	Nickname    string `json:"nickname,omitempty"`
	// passing or blocking
	Result string `json:"result"`
	// Text of the window stars! was showing
	EngineMessage string `json:"engine_message,omitempty"`
	// Other reason of the failure
	Error string `json:"error,omitempty"`
	// Screen of stars! when it was stopped (PNG encoded in base64)
	Screenshot string `json:"screenshot,omitempty"`
}

// TurnAttemptList is a list of TurnAttempt
type TurnAttemptList []TurnAttempt

// Scan implements the database/sql Scanner interface.
func (a *TurnAttemptList) Scan(src interface{}) error {
	var data pgtype.JSONB
	if err := data.Scan(src); err != nil {
		return err
	}
	if data.Status != pgtype.Present {
		return errors.New("scan of TurnAttemptList: cannot scan NULL value")
	}
	return data.AssignTo(a)
}

// Value implements the database/sql/driver Valuer interface.
func (a TurnAttemptList) Value() (driver.Value, error) {
	if a == nil {
		a = TurnAttemptList{}
	}
	var data pgtype.JSONB
	if err := data.Set(a); err != nil {
		return nil, err
	}
	return data.Value()
}

// Validate is required by the generated models
func (a *TurnAttemptList) Validate(formats strfmt.Registry) error {
	return nil
}

// ContextValidate is required by the generated models
func (a *TurnAttemptList) ContextValidate(ctx context.Context, formats strfmt.Registry) error {
	return nil
}
