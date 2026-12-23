CREATE TABLE IF NOT EXISTS local_fight_history (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    message TEXT NOT NULL,
    reported_at INTEGER NOT NULL,
    recipient_account TEXT NOT NULL DEFAULT '',
    recipient_user_id INTEGER NOT NULL DEFAULT 0,
    is_read INTEGER NOT NULL DEFAULT 0
);

CREATE INDEX IF NOT EXISTS local_fight_challenges
    ON local_fight_history (recipient_account, recipient_user_id, id)
    WHERE is_read = 0 AND recipient_user_id > 0;
