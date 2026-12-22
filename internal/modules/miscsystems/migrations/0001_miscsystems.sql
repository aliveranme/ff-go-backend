-- 账号级绑定状态：官方 tbl_game_user 的 email / phone / isBind / is_logout / auth。
-- 角色档 (roledata) 存不下账号级数据（切档/删档不应丢绑定），所以单独一张表。
CREATE TABLE misc_bindings (
	account_id   TEXT    PRIMARY KEY,
	email        TEXT    NOT NULL DEFAULT '0',
	phone        TEXT    NOT NULL DEFAULT '',
	is_bind      INTEGER NOT NULL DEFAULT 0 CHECK (is_bind IN (0, 1)),
	is_logout    INTEGER NOT NULL DEFAULT 0 CHECK (is_logout IN (0, 1)),
	auth         INTEGER NOT NULL DEFAULT 0 CHECK (auth IN (0, 1)),
	device_key   TEXT    NOT NULL DEFAULT '',
	updated_at_ms INTEGER NOT NULL
);

-- 邮箱/手机验证码：官方 RedisCache::setVerifyCode 的持久化等价物。
-- 键 = (purpose, send_key)，30 分钟有效，校验成功后一次性删除。
CREATE TABLE misc_verify_codes (
	purpose       TEXT    NOT NULL,
	send_key      TEXT    NOT NULL,
	code          TEXT    NOT NULL,
	expires_at_ms INTEGER NOT NULL,
	PRIMARY KEY (purpose, send_key)
);
