-- 列表按创建时间排序, 单机数据量不大, 一个覆盖排序列的索引足够。
CREATE INDEX idx_players_created_at_ms ON players (created_at_ms);
