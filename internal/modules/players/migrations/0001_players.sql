-- 玩家档案: 模块化单体的示例纵切片。
-- UUID 以 TEXT 存储; 时间统一用 UTC 毫秒整数, 便于排序且不受时区影响。
CREATE TABLE players (
	id            TEXT    PRIMARY KEY,
	name          TEXT    NOT NULL COLLATE NOCASE UNIQUE,
	level         INTEGER NOT NULL DEFAULT 1 CHECK (level >= 1),
	gold          INTEGER NOT NULL DEFAULT 0 CHECK (gold >= 0),
	created_at_ms INTEGER NOT NULL,
	updated_at_ms INTEGER NOT NULL
);
