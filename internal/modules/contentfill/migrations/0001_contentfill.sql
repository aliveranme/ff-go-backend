-- contentfill: 跨角色共享的门派振兴次数。
-- 角色档 (_contentFill) 只放本角色状态; 门派每日 3 次的总额必须全服共享。
CREATE TABLE IF NOT EXISTS contentfill_revitalization (
	family_id TEXT    NOT NULL,
	day       TEXT    NOT NULL,
	total     INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY (family_id, day)
);

CREATE TABLE IF NOT EXISTS contentfill_revitalization_roles (
	family_id TEXT    NOT NULL,
	day       TEXT    NOT NULL,
	role_key  TEXT    NOT NULL,
	times     INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY (family_id, day, role_key)
);
