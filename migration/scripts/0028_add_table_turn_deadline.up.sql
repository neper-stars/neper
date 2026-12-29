CREATE TABLE turn_deadline
(
    session_id VARCHAR PRIMARY KEY,
    minutes BIGINT NOT NULL CHECK (minutes > 0),
    -- give the missing players to AIs, instead of waiting for a manager
    replace_missing BOOLEAN NOT NULL,
    -- the turn that has to be played before due_at, none before the start of the game
    year INTEGER,
    due_at TIMESTAMP WITH TIME ZONE,
    -- due_at has passed and the turn waits for a manager
    missed BOOLEAN NOT NULL,

    FOREIGN KEY (session_id) REFERENCES session (id) ON DELETE CASCADE
);
