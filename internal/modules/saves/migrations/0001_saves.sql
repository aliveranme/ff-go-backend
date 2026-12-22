-- 存档：官方 5 个角色槽 + 每个 role 的原始角色档 + primeryKey 轮换。
CREATE TABLE role_saves (
	account_id    TEXT    NOT NULL,
	role_id       TEXT    NOT NULL,
	userid        INTEGER NOT NULL DEFAULT 0,
	slot_index    INTEGER NOT NULL DEFAULT 1 CHECK (slot_index BETWEEN 1 AND 5),
	document      BLOB    NOT NULL,
	sha256        TEXT    NOT NULL,
	updated_at_ms INTEGER NOT NULL,
	PRIMARY KEY (account_id, role_id)
);

CREATE INDEX idx_role_saves_user ON role_saves (account_id, userid);

CREATE TABLE account_slots (
	account_id    TEXT    NOT NULL,
	slot_index    INTEGER NOT NULL CHECK (slot_index BETWEEN 1 AND 5),
	role_id       TEXT    NOT NULL DEFAULT '',
	userid        INTEGER NOT NULL DEFAULT 0,
	active        INTEGER NOT NULL DEFAULT 0,
	updated_at_ms INTEGER NOT NULL,
	PRIMARY KEY (account_id, slot_index)
);

-- 上传/下载时轮换的防 SL 令牌；官方存 Redis，这里持久化到 SQLite。
CREATE TABLE primery_keys (
	account_id    TEXT    NOT NULL,
	userid        INTEGER NOT NULL,
	primery_key   TEXT    NOT NULL,
	updated_at_ms INTEGER NOT NULL,
	PRIMARY KEY (account_id, userid)
);

-- upload_user_file_4/5 的隔离原文（官方语义：损坏/反馈通道不覆盖活档）。
CREATE TABLE save_quarantine (
	id            INTEGER PRIMARY KEY AUTOINCREMENT,
	account_id    TEXT    NOT NULL,
	userid        INTEGER NOT NULL DEFAULT 0,
	reason        TEXT    NOT NULL,
	body          BLOB    NOT NULL,
	created_at_ms INTEGER NOT NULL
);

-- 存档备份包（v1/v2）元数据与文件，用于导入/导出。
CREATE TABLE save_archives (
	id            INTEGER PRIMARY KEY AUTOINCREMENT,
	account_id    TEXT    NOT NULL,
	format        TEXT    NOT NULL,
	version       INTEGER NOT NULL,
	manifest_json BLOB    NOT NULL,
	readme        BLOB    NOT NULL,
	sha256        TEXT    NOT NULL,
	size          INTEGER NOT NULL,
	files_count   INTEGER NOT NULL,
	imported_at_ms INTEGER NOT NULL
);

CREATE TABLE save_archive_files (
	archive_id INTEGER NOT NULL REFERENCES save_archives(id) ON DELETE CASCADE,
	position   INTEGER NOT NULL,
	path       TEXT    NOT NULL,
	size       INTEGER NOT NULL,
	sha256     TEXT    NOT NULL,
	data       BLOB    NOT NULL,
	PRIMARY KEY (archive_id, path)
);

CREATE INDEX idx_save_archive_files_pos ON save_archive_files (archive_id, position);
