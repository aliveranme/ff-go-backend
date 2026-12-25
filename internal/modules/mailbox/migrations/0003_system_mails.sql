CREATE TABLE IF NOT EXISTS mailbox_seeded (
	account_id    TEXT    NOT NULL,
	user_id       INTEGER NOT NULL,
	seed_key      TEXT    NOT NULL,
	created_at_ms INTEGER NOT NULL,
	PRIMARY KEY (account_id, user_id, seed_key)
);
