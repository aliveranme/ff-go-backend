package groupfight

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

// CronJiuling applies the segment effects once per two-hour slot during the session.
func (s *Service) CronJiuling(ctx context.Context) (map[string]any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := s.now()
	current := sessionCycle(now)
	out := map[string]any{}
	if !current.Contains(now) {
		return out, nil
	}
	rooms, err := s.roomsForCron(ctx, current.Key)
	if err != nil {
		return nil, err
	}
	err = s.roles.InTransaction(ctx, roomIdentities(rooms), func(tx *roledata.Transaction) error {
		result, err := tx.SQL.ExecContext(ctx, `INSERT INTO groupfight_jiuling_runs (cycle, slot) VALUES (?, ?)
			ON CONFLICT DO NOTHING`, current.Key, now.Unix()/7200)
		if err != nil {
			return fmt.Errorf("groupfight: recording jiuling slot: %w", err)
		}
		count, err := result.RowsAffected()
		if err != nil || count == 0 {
			return err
		}
		for _, snapshot := range rooms {
			room, err := reloadRoom(ctx, tx.SQL, snapshot)
			if err != nil {
				return err
			}
			if room == nil {
				continue
			}
			buffs, err := s.segmentBuffs(ctx, tx.SQL, room.SID, now)
			if err != nil {
				return err
			}
			entries, err := boardEntries(ctx, tx, room)
			if err != nil {
				return err
			}
			for i, entry := range entries {
				st := entry.State
				st.prepare(now)
				st.pruneBuffs(now)
				applyCrontabJiuling(&st, buffs.IDs, int64(i+1), now)
				if err := saveRoleState(ctx, tx, entry.Role, st); err != nil {
					return err
				}
			}
		}
		return nil
	})
	return out, err
}

// CronSettlement settles each active room and its role rewards in one transaction.
func (s *Service) CronSettlement(ctx context.Context) (map[string]any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	rooms, err := s.roomsForCron(ctx, "")
	if err != nil {
		return nil, err
	}
	if len(rooms) == 0 {
		return nil, failf(nil, "没有房间信息")
	}
	now := s.now()
	for _, snapshot := range rooms {
		if err := s.settleRoom(ctx, snapshot, now); err != nil {
			return nil, err
		}
	}
	clear(s.segRewards)
	return map[string]any{}, nil
}

// settleExpiredRooms catches up a device that was closed at the end of a round.
// Call it before handling requests that can initialize the next round.
func (s *Service) settleExpiredRooms(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := s.now()
	current := sessionCycle(now).Key
	if s.checkedCycle == current {
		return nil
	}
	rooms, err := s.roomsForCron(ctx, "")
	if err != nil {
		return err
	}
	for _, room := range rooms {
		end, err := strconv.ParseInt(room.Cycle, 10, 64)
		if err != nil {
			return fmt.Errorf("groupfight: parsing end of cycle %q: %w", room.Cycle, err)
		}
		if end <= now.Unix() {
			if err := s.settleRoom(ctx, room, now); err != nil {
				return err
			}
		}
	}
	clear(s.segRewards)
	s.checkedCycle = current
	return nil
}

func (s *Service) settleRoom(ctx context.Context, snapshot *roomState, now time.Time) error {
	return s.roles.InTransaction(ctx, roomIdentities([]*roomState{snapshot}), func(tx *roledata.Transaction) error {
		room, err := reloadRoom(ctx, tx.SQL, snapshot)
		if err != nil || room == nil {
			return err
		}
		entries, err := boardEntries(ctx, tx, room)
		if err != nil {
			return err
		}
		successNum := int64(3)
		if room.WinnerUID != 0 {
			successNum = 2
		}
		for i, entry := range entries {
			if err := s.settleMember(ctx, tx, room, entry, int64(i+1), successNum, now); err != nil {
				return err
			}
		}
		if _, err := tx.SQL.ExecContext(ctx, `UPDATE groupfight_rooms SET settled = 1 WHERE id = ?`, room.ID); err != nil {
			return fmt.Errorf("groupfight: closing room: %w", err)
		}
		if _, err := tx.SQL.ExecContext(ctx, `DELETE FROM groupfight_members WHERE room_id = ?`, room.ID); err != nil {
			return fmt.Errorf("groupfight: clearing settled membership: %w", err)
		}
		return nil
	})
}

func (s *Service) settleMember(
	ctx context.Context,
	tx *roledata.Transaction,
	room *roomState,
	entry boardEntry,
	rank, successNum int64,
	now time.Time,
) error {
	st := entry.State
	settleKey := sessionCycle(now).Key
	settled := st.Settlement != nil && st.Settlement.Cycle == settleKey
	if settled && st.Settlement.Applied {
		return nil
	}
	var rewardIDs []string
	var levelUp bool
	if settled {
		rewardIDs = st.Settlement.RewardIDs
		levelUp = st.Settlement.LevelUp
	} else {
		levelUp = entry.Member.UID == room.WinnerUID || (st.HomeWinTimes >= winNum && rank <= successNum)
		if levelUp {
			rewardIDs = s.settlementRewardsLocked(&st, rank, now)
			if st.SID < s.content.SegmentCount() {
				st.SID++
			}
		} else {
			rewardIDs = []string{"canyujiang"}
		}
	}
	for _, rewardID := range rewardIDs {
		if strings.TrimSpace(rewardID) != "" {
			entry.Role.AddItem(rewardID, 1)
		}
	}
	st.roll(settleKey, now)
	st.Settlement = &settlementState{Cycle: settleKey, Applied: true, LevelUp: levelUp, RewardIDs: rewardIDs}
	return saveRoleState(ctx, tx, entry.Role, st)
}

func (s *Service) roomsForCron(ctx context.Context, key string) ([]*roomState, error) {
	rooms := []*roomState{}
	err := s.roles.InTransaction(ctx, nil, func(tx *roledata.Transaction) error {
		ids, err := activeRoomIDs(ctx, tx.SQL, key)
		if err != nil {
			return err
		}
		for _, id := range ids {
			room, err := roomByID(ctx, tx.SQL, id)
			if err != nil {
				return err
			}
			rooms = append(rooms, room)
		}
		return nil
	})
	return rooms, err
}

func activeRoomIDs(ctx context.Context, tx *sql.Tx, key string) ([]int64, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id FROM groupfight_rooms
		WHERE settled = 0 AND (? = '' OR cycle = ?) ORDER BY id`, key, key)
	if err != nil {
		return nil, fmt.Errorf("groupfight: reading active rooms: %w", err)
	}
	defer rows.Close()
	ids := []int64{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("groupfight: scanning active room: %w", err)
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func reloadRoom(ctx context.Context, tx *sql.Tx, snapshot *roomState) (*roomState, error) {
	room, err := roomByID(ctx, tx, snapshot.ID)
	if err != nil || room == nil {
		return room, err
	}
	if !slices.Equal(room.Members, snapshot.Members) {
		return nil, fmt.Errorf("groupfight: room %d changed during scheduled operation", room.ID)
	}
	return room, nil
}

func roomIdentities(rooms []*roomState) []roledata.Identity {
	ids := []roledata.Identity{}
	for _, room := range rooms {
		for _, member := range room.Members {
			ids = append(ids, member.Identity)
		}
	}
	return ids
}
