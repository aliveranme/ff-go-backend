-- 账号/存档域：档案位共享 saves 模块的 account_slots/role_saves，
-- 这里只保存 account_archive.py 独有的账号级状态与清理账本。
CREATE TABLE archive_accounts (
	account_id     TEXT    PRIMARY KEY,
	partition_id   INTEGER NOT NULL DEFAULT 0,
	email          TEXT    NOT NULL DEFAULT '',
	phone          TEXT    NOT NULL DEFAULT '',
	bound_key      TEXT    NOT NULL DEFAULT '',
	is_logout      INTEGER NOT NULL DEFAULT 0,
	blacklisted    INTEGER NOT NULL DEFAULT 0,
	login_count    INTEGER NOT NULL DEFAULT 0,
	last_login_ms  INTEGER NOT NULL DEFAULT 0,
	logout_url     TEXT    NOT NULL DEFAULT '',
	created_at_ms  INTEGER NOT NULL,
	updated_at_ms  INTEGER NOT NULL
);

-- 服务端分区表（客户端没有分区配置）。
CREATE TABLE archive_partitions (
	id                     INTEGER PRIMARY KEY,
	partition_name         TEXT    NOT NULL,
	partition_title        TEXT    NOT NULL,
	partition_desc         TEXT    NOT NULL,
	channel                TEXT    NOT NULL,
	platform               TEXT    NOT NULL,
	channel_num            INTEGER NOT NULL DEFAULT 0,
	is_open                TEXT    NOT NULL DEFAULT 'Y',
	should_select_migrate  INTEGER NOT NULL DEFAULT 0
);

INSERT OR IGNORE INTO archive_partitions
	(id, partition_name, partition_title, partition_desc, channel, platform, channel_num, is_open, should_select_migrate)
VALUES
	(1, 'wudong', '武动仙途 [1区]', '水墨江湖 · 本地服务器', 'wudong', 'android', 1, 'Y', 0),
	(2, 'wudong_2', '武动仙途 [2区]', '来自本地服务器的分区', 'wudong', 'android', 2, 'Y', 0);

CREATE TABLE archive_partition_history (
	id            INTEGER PRIMARY KEY AUTOINCREMENT,
	account_id    TEXT    NOT NULL,
	partition_id  INTEGER NOT NULL,
	created_at_ms INTEGER NOT NULL
);

CREATE INDEX idx_archive_partition_history_account
	ON archive_partition_history (account_id, id DESC);

-- 设备/邮箱登录绑定（Python 的 state.bindings：key -> uuid）。
CREATE TABLE archive_bindings (
	bind_key      TEXT    PRIMARY KEY,
	account_id    TEXT    NOT NULL,
	created_at_ms INTEGER NOT NULL,
	updated_at_ms INTEGER NOT NULL
);

CREATE INDEX idx_archive_bindings_account ON archive_bindings (account_id);

-- 邮箱/手机验证码离线账本；send_verify_code 模块接入后写入这里。
CREATE TABLE archive_verify_codes (
	bind_key      TEXT    PRIMARY KEY,
	code          TEXT    NOT NULL,
	expires_at_ms INTEGER NOT NULL,
	created_at_ms INTEGER NOT NULL
);

-- 埋点/问卷/商店清理使用的记录账本。
CREATE TABLE archive_records (
	id            INTEGER PRIMARY KEY AUTOINCREMENT,
	account_id    TEXT    NOT NULL,
	bucket        TEXT    NOT NULL,
	payload       TEXT    NOT NULL,
	created_at_ms INTEGER NOT NULL
);

CREATE INDEX idx_archive_records_bucket ON archive_records (account_id, bucket);

CREATE TABLE archive_counters (
	account_id TEXT    NOT NULL,
	bucket     TEXT    NOT NULL,
	value      INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY (account_id, bucket)
);

-- 每日游戏时长（客户端上报累计值，服务端取最大值）。
CREATE TABLE archive_game_time (
	account_id    TEXT    NOT NULL,
	day           TEXT    NOT NULL,
	total_seconds INTEGER NOT NULL DEFAULT 0,
	last_report   INTEGER NOT NULL DEFAULT 0,
	reports       INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY (account_id, day)
);

-- 活动标记：按 activity_id/key 幂等持久化。
CREATE TABLE archive_product_marks (
	account_id    TEXT    NOT NULL,
	mark_key      TEXT    NOT NULL,
	activity_id   TEXT    NOT NULL DEFAULT '',
	key_value     TEXT    NOT NULL DEFAULT '',
	created_at_ms INTEGER NOT NULL,
	PRIMARY KEY (account_id, mark_key)
);

-- 登录天数计数（Python state.login_days）。
CREATE TABLE archive_login_days (
	account_id TEXT    NOT NULL,
	day        TEXT    NOT NULL,
	count      INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY (account_id, day)
);
