-- 钱包账本：唯一真源。账号级币种 role_id=''，其余币种按角色分桶。
CREATE TABLE wallets (
	account_id    TEXT    NOT NULL,
	role_id       TEXT    NOT NULL DEFAULT '',
	currency      TEXT    NOT NULL,
	balance       INTEGER NOT NULL CHECK (balance >= 0),
	updated_at_ms INTEGER NOT NULL,
	PRIMARY KEY (account_id, role_id, currency)
);

-- 持久流水 + 幂等键；同一 key 只允许一次业务效果。
CREATE TABLE wallet_transactions (
	seq            INTEGER PRIMARY KEY AUTOINCREMENT,
	idempotency_key TEXT    NOT NULL UNIQUE,
	account_id     TEXT    NOT NULL,
	role_id        TEXT    NOT NULL DEFAULT '',
	currency       TEXT    NOT NULL,
	delta          INTEGER NOT NULL CHECK (delta != 0),
	balance_after  INTEGER NOT NULL CHECK (balance_after >= 0),
	reference      TEXT    NOT NULL DEFAULT '',
	created_at_ms  INTEGER NOT NULL
);

CREATE INDEX idx_wallet_tx_scope
	ON wallet_transactions (account_id, role_id, seq DESC);
