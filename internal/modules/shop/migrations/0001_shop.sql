-- 商店域的服务端审计账。
--
-- 权威状态（限购/库存/货架/订单/收据）全部落在角色档的 `_shop` 字段里,
-- 与客户端存档同一次 roledata.Update 写入, 因此一次购买是原子的。
-- 本表只是**只读审计**: 记录服务端真正结算过的请求, 便于对账与排障,
-- 不参与业务判定, 写入失败只记日志。
CREATE TABLE IF NOT EXISTS shop_purchases (
    seq          INTEGER PRIMARY KEY AUTOINCREMENT,
    account_id   TEXT    NOT NULL,
    user_id      INTEGER NOT NULL,
    request_key  TEXT    NOT NULL,
    endpoint     TEXT    NOT NULL,
    item_id      TEXT    NOT NULL DEFAULT '',
    currency     TEXT    NOT NULL DEFAULT '',
    amount       INTEGER NOT NULL DEFAULT 0,
    quantity     INTEGER NOT NULL DEFAULT 0,
    created_at_ms INTEGER NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS shop_purchases_request
    ON shop_purchases (account_id, user_id, request_key);

CREATE INDEX IF NOT EXISTS shop_purchases_role
    ON shop_purchases (account_id, user_id, seq DESC);
