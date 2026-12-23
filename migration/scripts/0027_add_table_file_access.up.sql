CREATE TABLE file_access
(
    id VARCHAR PRIMARY KEY,
    session_id VARCHAR NOT NULL,
    -- no foreign key, and a copy of the nickname: players can still read this when the user is deleted
    user_profile_id VARCHAR NOT NULL,
    nickname VARCHAR NOT NULL,
    year INTEGER NOT NULL,
    all_years BOOLEAN NOT NULL,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL,

    FOREIGN KEY (session_id) REFERENCES session (id) ON DELETE CASCADE
);
CREATE INDEX file_access_session_id ON file_access (session_id);
