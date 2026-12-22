CREATE TABLE IF NOT EXISTS advertise_events (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    kind       TEXT NOT NULL,
    clickid    TEXT NOT NULL DEFAULT '',
    adid       TEXT NOT NULL DEFAULT '',
    status     INTEGER NOT NULL DEFAULT 0,
    errcode    INTEGER NOT NULL DEFAULT 0,
    errmsg     TEXT NOT NULL DEFAULT '',
    extra      TEXT NOT NULL DEFAULT '',
    other      TEXT NOT NULL DEFAULT '',
    account_id TEXT NOT NULL DEFAULT '',
    user_id    INTEGER NOT NULL DEFAULT 0,
    channel    TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS advertise_events_kind ON advertise_events(kind, id);
