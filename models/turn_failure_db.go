package models

// TurnFailureDB tells the managers of a session why a turn could not be generated.
// Only the last failure of each turn is kept.
// dbtable:"turn_failure" dbpkey:"id"
type TurnFailureDB struct {
	TurnFailure
}
