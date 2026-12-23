CREATE TABLE turn_failure
(
    id VARCHAR PRIMARY KEY,
    session_id VARCHAR NOT NULL,
    year INTEGER NOT NULL,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL,
    summary VARCHAR NOT NULL,
    attempts JSONB NOT NULL DEFAULT '[]'::JSONB,

    FOREIGN KEY (session_id) REFERENCES session (id) ON DELETE CASCADE,
    UNIQUE (session_id, year)
);
