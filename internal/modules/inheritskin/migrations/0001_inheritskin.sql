-- 传承链: 官方 tbl_next_role 的等价物, 按账号持久化。
-- status: 0 待完成(已取名, 客户端正在造新角色) / 1 已传承。
-- role_attr 存退隐角色当时的整份角色档快照, 供 get_chuanchen_user_info 取任意属性。
-- parent_skills 存可请教的江湖书页武学(id+exp), 供 get_other_skills。
CREATE TABLE inheritskin_chain (
	account_id     TEXT    NOT NULL,
	seq            INTEGER NOT NULL CHECK (seq > 0),
	flag           INTEGER NOT NULL DEFAULT 1,
	old_user_id    INTEGER NOT NULL,
	old_name       TEXT    NOT NULL DEFAULT '',
	new_user_id    INTEGER NOT NULL,
	new_name       TEXT    NOT NULL DEFAULT '',
	status         INTEGER NOT NULL DEFAULT 0 CHECK (status IN (0, 1)),
	role_attr      TEXT    NOT NULL DEFAULT '{}',
	parent_skills  TEXT    NOT NULL DEFAULT '[]',
	role_digest    TEXT    NOT NULL DEFAULT '',
	created_at_ms  INTEGER NOT NULL,
	finished_at_ms INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY (account_id, seq)
);

-- 同一账号同时只能有一条未完成的传承 (官方 begin 的「未完成的传承」分支)。
CREATE UNIQUE INDEX inheritskin_chain_pending
	ON inheritskin_chain (account_id) WHERE status = 0;

CREATE INDEX inheritskin_chain_new_user
	ON inheritskin_chain (account_id, new_user_id);

-- 继承人 userid 由自增序号分配 (官方是 tbl_user 自增主键)。
CREATE TABLE inheritskin_heir_ids (
	id            INTEGER PRIMARY KEY AUTOINCREMENT,
	account_id    TEXT    NOT NULL,
	created_at_ms INTEGER NOT NULL
);

-- 苍黄翻复(UI 皮肤)账: 官方 tbl_user_ui, 皮肤随传承转移, 因此归账号级。
CREATE TABLE inheritskin_theme (
	account_id      TEXT    NOT NULL,
	ui_id           TEXT    NOT NULL,
	ui_name         TEXT    NOT NULL DEFAULT '',
	price           INTEGER NOT NULL DEFAULT 0,
	is_used         INTEGER NOT NULL DEFAULT 0 CHECK (is_used IN (0, 1)),
	purchased_at_ms INTEGER NOT NULL,
	PRIMARY KEY (account_id, ui_id)
);

-- 同一账号只会有一套皮肤处于使用中。
CREATE UNIQUE INDEX inheritskin_theme_used
	ON inheritskin_theme (account_id) WHERE is_used = 1;

-- 洗髓/洗点上报记录: 官方 tbl_wash_attribute_record, 只追加不覆盖。
CREATE TABLE inheritskin_wash_record (
	id            INTEGER PRIMARY KEY AUTOINCREMENT,
	account_id    TEXT    NOT NULL,
	user_id       INTEGER NOT NULL,
	record        TEXT    NOT NULL,
	created_at_ms INTEGER NOT NULL
);

CREATE INDEX inheritskin_wash_record_owner
	ON inheritskin_wash_record (account_id, user_id, id);
