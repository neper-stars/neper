package models

// FileAccessDB tells the players that someone downloaded the files of everyone during the game.
// dbtable:"file_access" dbpkey:"id"
type FileAccessDB struct {
	FileAccess
}
