-- Keep delivered rows so producer retries cannot recreate deleted or expired mail.
CREATE TABLE mailbox_notices (
	id           INTEGER PRIMARY KEY AUTOINCREMENT,
	account_id   TEXT    NOT NULL,
	user_id      INTEGER NOT NULL,
	notice_key   TEXT    NOT NULL,
	title        TEXT    NOT NULL,
	contents     TEXT    NOT NULL,
	delivered_at INTEGER,
	UNIQUE (account_id, user_id, notice_key)
);

CREATE INDEX idx_mailbox_notices_pending
	ON mailbox_notices (account_id, user_id, id) WHERE delivered_at IS NULL;
