package groupfight

import (
	"context"
	"database/sql"
	json "encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"time"
)

type segmentBuff struct {
	IDs       []string
	ExpiresAt int64
}

func (s *Service) segmentBuffs(ctx context.Context, tx *sql.Tx, sid int64, now time.Time) (segmentBuff, error) {
	def, ok := s.content.Segment(sid)
	if !ok {
		return segmentBuff{IDs: []string{}}, nil
	}
	var ids []byte
	var buffs segmentBuff
	err := tx.QueryRowContext(ctx, `SELECT buff_ids, expires_at FROM groupfight_segment_buffs WHERE segment = ?`, sid).
		Scan(&ids, &buffs.ExpiresAt)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return segmentBuff{}, fmt.Errorf("groupfight: reading segment buffs: %w", err)
	}
	if err == nil && buffs.ExpiresAt > now.Unix() {
		if err := json.Unmarshal(ids, &buffs.IDs); err != nil {
			return segmentBuff{}, fmt.Errorf("groupfight: decoding segment buffs: %w", err)
		}
		return buffs, nil
	}
	buffs = segmentBuff{IDs: pickBuffs(def.Buffs, def.RandNum, s.random), ExpiresAt: now.Add(6 * time.Hour).Unix()}
	ids, err = json.Marshal(buffs.IDs)
	if err != nil {
		return segmentBuff{}, fmt.Errorf("groupfight: encoding segment buffs: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO groupfight_segment_buffs (segment, buff_ids, expires_at) VALUES (?, ?, ?)
		ON CONFLICT(segment) DO UPDATE SET buff_ids = excluded.buff_ids, expires_at = excluded.expires_at`,
		sid, ids, buffs.ExpiresAt); err != nil {
		return segmentBuff{}, fmt.Errorf("groupfight: storing segment buffs: %w", err)
	}
	return buffs, nil
}

func pickBuffs(source []string, count int, random func(int) int) []string {
	count = min(count, len(source))
	if count <= 0 {
		return []string{}
	}
	pool := slices.Clone(source)
	for i := range count {
		remaining := len(pool) - i
		j := i + random(remaining)%remaining
		pool[i], pool[j] = pool[j], pool[i]
	}
	return pool[:count]
}

type cachedReward struct {
	EquipID   string
	ExpiresAt int64
}

// rewardCacheLocked picks one reward by segment and kind, for up to six hours.
func (s *Service) rewardCacheLocked(sid int64, kind string, now time.Time) (string, int64) {
	def, ok := s.content.Segment(sid)
	if !ok {
		return "", 0
	}
	pool := def.NorRewards
	if kind == "headReward" {
		pool = def.HeadRewards
	}
	if s.segRewards[sid] == nil {
		s.segRewards[sid] = map[string]*cachedReward{}
	}
	cached := s.segRewards[sid][kind]
	if cached == nil || cached.ExpiresAt <= now.Unix() {
		equip := ""
		if len(pool) > 0 {
			equip = pool[s.random(len(pool))%len(pool)]
		}
		cached = &cachedReward{EquipID: equip, ExpiresAt: now.Add(s.content.refreshExpire).Unix()}
		s.segRewards[sid][kind] = cached
	}
	return cached.EquipID, max(0, cached.ExpiresAt-now.Unix())
}
