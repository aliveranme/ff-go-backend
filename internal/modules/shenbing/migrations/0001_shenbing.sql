-- 神兵域的账号级账本。神兵本体属于角色存档（shenBingItems），这里只存
-- 官方服务端原本放在独立数据表里的部分：淬炼次数、客户端数据状态、元宝
-- 流水幂等键，以及请求重放回执。

-- 官方 `tbl_weapon_cuilian`：uid + weapon_id + item_id，number=成功次数，
-- number2=失败次数。get_weapon_cuilian_num 只回 number。
CREATE TABLE shenbing_cuilian (
	account_id TEXT    NOT NULL,
	user_id    INTEGER NOT NULL,
	weapon_id  TEXT    NOT NULL,
	item_id    TEXT    NOT NULL,
	success    INTEGER NOT NULL DEFAULT 0 CHECK (success >= 0),
	failure    INTEGER NOT NULL DEFAULT 0 CHECK (failure >= 0),
	updated_at INTEGER NOT NULL,
	PRIMARY KEY (account_id, user_id, weapon_id, item_id)
);

CREATE INDEX idx_shenbing_cuilian_weapon
	ON shenbing_cuilian (account_id, user_id, weapon_id);

-- 官方 ClientData::updateDataState 的 (数据标识, 状态)。
CREATE TABLE shenbing_data_state (
	account_id TEXT    NOT NULL,
	user_id    INTEGER NOT NULL,
	data_id    TEXT    NOT NULL,
	state      INTEGER NOT NULL,
	updated_at INTEGER NOT NULL,
	PRIMARY KEY (account_id, user_id, data_id)
);

-- remove_yuanbao/<num>/<trans_id> 的永久幂等账：同一流水号只扣一次。
CREATE TABLE shenbing_yuanbao_tx (
	account_id    TEXT    NOT NULL,
	user_id       INTEGER NOT NULL,
	trans_id      TEXT    NOT NULL,
	num           INTEGER NOT NULL,
	balance_after INTEGER NOT NULL,
	created_at    INTEGER NOT NULL,
	PRIMARY KEY (account_id, user_id, trans_id)
);

-- 客户端 HTTP 层丢响应后会重发同一请求；这里保存限时回执，避免重复记账。
CREATE TABLE shenbing_idempotency (
	account_id   TEXT    NOT NULL,
	user_id      INTEGER NOT NULL,
	kind         TEXT    NOT NULL,
	request_key  TEXT    NOT NULL,
	response     TEXT    NOT NULL,
	created_at_ms INTEGER NOT NULL,
	PRIMARY KEY (account_id, user_id, kind, request_key)
);
