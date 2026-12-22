-- 邮箱账：与 Python 的 mailbox_state.json 同归属 —— 角色级、独立于客户端存档。
-- 客户端上传存档不会覆盖这里，所以「领没领过」不会因为一次存档上传而丢失。

CREATE TABLE mailbox_state (
	account_id       TEXT    NOT NULL,
	user_id          INTEGER NOT NULL,
	next_id          INTEGER NOT NULL CHECK (next_id > 0),
	currency_version INTEGER NOT NULL CHECK (currency_version > 0),
	updated_at_ms    INTEGER NOT NULL,
	PRIMARY KEY (account_id, user_id)
);

-- 每封邮件一行；seq 保持 Python 列表的插入顺序（删除后不回填）。
-- attachments 存 Python 契约里的六类附件 JSON，state 字段随领取变化。
CREATE TABLE mailbox_messages (
	seq         INTEGER PRIMARY KEY AUTOINCREMENT,
	account_id  TEXT    NOT NULL,
	user_id     INTEGER NOT NULL,
	mail_id     INTEGER NOT NULL CHECK (mail_id > 0),
	title       TEXT    NOT NULL DEFAULT '',
	contents    TEXT    NOT NULL DEFAULT '',
	is_read     INTEGER NOT NULL DEFAULT 0,
	is_get      INTEGER NOT NULL DEFAULT 0,
	expire_at   INTEGER NOT NULL DEFAULT 0,
	attachments TEXT    NOT NULL DEFAULT '{}',
	UNIQUE (account_id, user_id, mail_id)
);

CREATE INDEX idx_mailbox_messages_owner
	ON mailbox_messages (account_id, user_id, seq);
