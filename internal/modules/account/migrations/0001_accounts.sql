-- 账号与角色元数据；角色档正文由 saves 模块按 (account_id, userid) 保存。
CREATE TABLE accounts (
	account_id      TEXT    PRIMARY KEY,
	channel         TEXT    NOT NULL DEFAULT '',
	active_userid   INTEGER NOT NULL DEFAULT 0,
	slots_bought    INTEGER NOT NULL DEFAULT 1 CHECK (slots_bought >= 1),
	created_at_ms   INTEGER NOT NULL,
	updated_at_ms   INTEGER NOT NULL
);

CREATE TABLE account_roles (
	userid          INTEGER PRIMARY KEY AUTOINCREMENT,
	account_id      TEXT    NOT NULL REFERENCES accounts(account_id) ON DELETE CASCADE,
	role_id         TEXT    NOT NULL UNIQUE,
	name            TEXT    NOT NULL DEFAULT '',
	created_at_ms   INTEGER NOT NULL,
	updated_at_ms   INTEGER NOT NULL
);

CREATE INDEX idx_account_roles_account ON account_roles (account_id);
