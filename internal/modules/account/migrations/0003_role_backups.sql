-- 角色重置/删除前保留归档副本，便于审计与恢复；不出现在正常角色列表中。
CREATE TABLE IF NOT EXISTS account_role_backups (
	id            INTEGER PRIMARY KEY AUTOINCREMENT,
	account_id    TEXT    NOT NULL,
	userid        INTEGER NOT NULL,
	role_id       TEXT    NOT NULL DEFAULT '',
	name          TEXT    NOT NULL DEFAULT '',
	document      BLOB,
	reason        TEXT    NOT NULL DEFAULT 'create_role',
	created_at_ms INTEGER NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_account_role_backups_account
	ON account_role_backups (account_id, id DESC);
