-- The wait after each break: from the break's end until focus began again
-- (outcome 'started' by the user or 'auto' on its own), or until the wait
-- ended without it ('done': Done for now; 'lapsed': too long). Stats show
-- how long coming back takes.
CREATE TABLE break_returns (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    break_kind TEXT    NOT NULL,
    mode       TEXT    NOT NULL DEFAULT '',
    ended_at   INTEGER NOT NULL,
    closed_at  INTEGER NOT NULL,
    outcome    TEXT    NOT NULL
);
CREATE INDEX break_returns_ended ON break_returns (ended_at);
