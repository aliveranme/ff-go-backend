CREATE TABLE groupfight_rooms (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    cycle TEXT NOT NULL,
    segment INTEGER NOT NULL,
    name TEXT NOT NULL,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    winner_uid INTEGER NOT NULL DEFAULT 0,
    is_full INTEGER NOT NULL DEFAULT 0,
    settled INTEGER NOT NULL DEFAULT 0
);

CREATE INDEX groupfight_active_rooms ON groupfight_rooms (cycle, segment, is_full, id) WHERE settled = 0;

CREATE TABLE groupfight_members (
    room_id INTEGER NOT NULL REFERENCES groupfight_rooms (id),
    cycle TEXT NOT NULL,
    account_id TEXT NOT NULL,
    user_id INTEGER NOT NULL,
    uid INTEGER NOT NULL,
    PRIMARY KEY (room_id, uid),
    UNIQUE (cycle, account_id, user_id)
);

CREATE INDEX groupfight_member_role ON groupfight_members (account_id, user_id, room_id);

CREATE TABLE groupfight_jiuling_runs (
    cycle TEXT NOT NULL,
    slot INTEGER NOT NULL,
    PRIMARY KEY (cycle, slot)
);

CREATE TABLE groupfight_segment_buffs (
    segment INTEGER PRIMARY KEY,
    buff_ids TEXT NOT NULL,
    expires_at INTEGER NOT NULL
);

CREATE TABLE groupfight_notices (
    id INTEGER PRIMARY KEY,
    room_id INTEGER NOT NULL REFERENCES groupfight_rooms (id),
    account_id TEXT NOT NULL,
    user_id INTEGER NOT NULL,
    notice_key TEXT NOT NULL UNIQUE,
    title TEXT NOT NULL,
    body TEXT NOT NULL,
    delivered INTEGER NOT NULL DEFAULT 0,
    last_error TEXT NOT NULL DEFAULT ''
);

CREATE INDEX groupfight_pending_notices ON groupfight_notices (room_id, id) WHERE delivered = 0;
CREATE INDEX groupfight_pending_recipients ON groupfight_notices (account_id, user_id, id) WHERE delivered = 0;
