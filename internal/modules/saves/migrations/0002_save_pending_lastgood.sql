-- 存档导入待恢复标记：导入事务提交时写入，客户端带 receipt 成功回传后才清除。
-- 未带 receipt 的旧本地档上传一律回 409 importPending，避免把刚导入的档打回。
CREATE TABLE IF NOT EXISTS save_import_pending (
	account_id     TEXT    PRIMARY KEY,
	receipt        TEXT    NOT NULL,
	imported_at_ms INTEGER NOT NULL
);

-- 角色档上一份有效副本：每次覆盖前保留，活档损坏/校验和不符时回退。
CREATE TABLE IF NOT EXISTS role_save_lastgood (
	account_id    TEXT    NOT NULL,
	role_id       TEXT    NOT NULL,
	userid        INTEGER NOT NULL DEFAULT 0,
	slot_index    INTEGER NOT NULL DEFAULT 1,
	document      BLOB    NOT NULL,
	sha256        TEXT    NOT NULL,
	updated_at_ms INTEGER NOT NULL,
	PRIMARY KEY (account_id, role_id)
);
