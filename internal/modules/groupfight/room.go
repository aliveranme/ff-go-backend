package groupfight

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

type cycle struct {
	Key   string
	Begin time.Time
	End   time.Time
}

func (c cycle) Contains(now time.Time) bool {
	return !now.Before(c.Begin) && now.Before(c.End)
}

// Sessions end every two days at 05:00, with a four-hour break before fighting resumes.
func sessionCycle(now time.Time) cycle {
	delta := now.Sub(sessionAnchor)
	index := int64(delta / sessionPeriod)
	if delta < 0 && delta%sessionPeriod != 0 {
		index--
	}
	end := sessionAnchor.Add(time.Duration(index+1) * sessionPeriod)
	return cycle{
		Key:   strconv.FormatInt(end.Unix(), 10),
		Begin: end.Add(-sessionBattle),
		End:   end,
	}
}

type roomMember struct {
	roledata.Identity
	UID int64
}

type roomState struct {
	ID        int64
	Cycle     string
	Name      string
	SID       int64
	CreatedAt int64
	UpdatedAt int64
	WinnerUID int64
	IsFull    bool
	Members   []roomMember
}

func (r *roomState) wireID() string {
	return "room" + time.Unix(r.CreatedAt, 0).Format("060102") + strconv.FormatInt(r.ID, 10)
}

func (r *roomState) opponent(home roledata.Identity, uid int64) (roomMember, bool) {
	if r != nil {
		for _, member := range r.Members {
			if member.UID == uid && member.Identity != home {
				return member, true
			}
		}
	}
	return roomMember{}, false
}

func (r *roomState) availableUID(uid int64) int64 {
	used := func(uid int64) bool {
		return slices.ContainsFunc(r.Members, func(member roomMember) bool { return member.UID == uid })
	}
	if !used(uid) {
		return uid
	}
	// Keep the alias numeric and within the client's signed 32-bit range.
	for candidate := int64(2_000_000_000); ; candidate-- {
		if !used(candidate) {
			return candidate
		}
	}
}

const roomColumns = `r.id, r.cycle, r.segment, r.name, r.created_at, r.updated_at, r.winner_uid, r.is_full`

func readRoom(row *sql.Row) (*roomState, error) {
	var room roomState
	err := row.Scan(&room.ID, &room.Cycle, &room.SID, &room.Name,
		&room.CreatedAt, &room.UpdatedAt, &room.WinnerUID, &room.IsFull)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("groupfight: reading room: %w", err)
	}
	return &room, nil
}

func loadMembers(ctx context.Context, tx *sql.Tx, room *roomState) error {
	if room == nil {
		return nil
	}
	rows, err := tx.QueryContext(ctx, `SELECT account_id, user_id, uid FROM groupfight_members
		WHERE room_id = ? ORDER BY rowid`, room.ID)
	if err != nil {
		return fmt.Errorf("groupfight: reading members: %w", err)
	}
	defer rows.Close()
	room.Members = []roomMember{}
	for rows.Next() {
		var member roomMember
		if err := rows.Scan(&member.AccountID, &member.UserID, &member.UID); err != nil {
			return fmt.Errorf("groupfight: scanning member: %w", err)
		}
		room.Members = append(room.Members, member)
	}
	return rows.Err()
}

func roomForMember(ctx context.Context, tx *sql.Tx, key string, id roledata.Identity) (*roomState, error) {
	room, err := readRoom(tx.QueryRowContext(ctx, `SELECT `+roomColumns+` FROM groupfight_members m
		JOIN groupfight_rooms r ON r.id = m.room_id
		WHERE m.cycle = ? AND m.account_id = ? AND m.user_id = ? AND r.settled = 0`,
		key, id.AccountID, id.UserID))
	if err != nil {
		return nil, err
	}
	return room, loadMembers(ctx, tx, room)
}

func roomByID(ctx context.Context, tx *sql.Tx, id int64) (*roomState, error) {
	room, err := readRoom(tx.QueryRowContext(ctx, `SELECT `+roomColumns+` FROM groupfight_rooms r
		WHERE r.id = ? AND r.settled = 0`, id))
	if err != nil {
		return nil, err
	}
	return room, loadMembers(ctx, tx, room)
}

func (s *Service) joinRoom(ctx context.Context, tx *sql.Tx, st *state, id roledata.Identity, now time.Time) (*roomState, error) {
	room, err := roomForMember(ctx, tx, st.Cycle, id)
	if err != nil {
		return nil, err
	}
	if room != nil {
		for _, member := range room.Members {
			if member.Identity == id {
				st.RoomID = room.wireID()
				st.UID = strconv.FormatInt(member.UID, 10)
				return room, nil
			}
		}
	}

	room, err = readRoom(tx.QueryRowContext(ctx, `SELECT `+roomColumns+` FROM groupfight_rooms r
		WHERE r.cycle = ? AND r.segment = ? AND r.is_full = 0 AND r.settled = 0 ORDER BY r.id DESC LIMIT 1`,
		st.Cycle, st.SID))
	if err != nil {
		return nil, err
	}
	if room == nil {
		room, err = s.createRoom(ctx, tx, st, now)
	} else {
		err = loadMembers(ctx, tx, room)
	}
	if err != nil {
		return nil, err
	}
	if st.RoomID != "0" {
		// Older role saves only had a room string. Keep earned scores while
		// discarding opponent references from rooms that predate membership storage.
		st.LastFightUID = 0
		st.LastFightTime = 0
		st.LastReport = nil
		clear(st.Reports)
		st.resetContinueWin()
		st.Wins = nil
		st.Lose = nil
	}
	member := roomMember{Identity: id, UID: room.availableUID(id.UserID)}
	if _, err := tx.ExecContext(ctx, `INSERT INTO groupfight_members (room_id, cycle, account_id, user_id, uid)
		VALUES (?, ?, ?, ?, ?)`, room.ID, st.Cycle, id.AccountID, id.UserID, member.UID); err != nil {
		return nil, fmt.Errorf("groupfight: adding room member: %w", err)
	}
	room.Members = append(room.Members, member)
	room.UpdatedAt = now.Unix()
	room.IsFull = len(room.Members) == groupSize
	if _, err := tx.ExecContext(ctx, `UPDATE groupfight_rooms SET updated_at = ?, is_full = ? WHERE id = ?`,
		room.UpdatedAt, room.IsFull, room.ID); err != nil {
		return nil, fmt.Errorf("groupfight: updating room occupancy: %w", err)
	}
	if room.IsFull {
		if err := queueRoomFull(ctx, tx, room); err != nil {
			return nil, err
		}
	}
	st.RoomID = room.wireID()
	st.UID = strconv.FormatInt(member.UID, 10)
	return room, nil
}

func memberID(st *state) int64 {
	id, _ := strconv.ParseInt(st.UID, 10, 64)
	return id
}

func (s *Service) createRoom(ctx context.Context, tx *sql.Tx, st *state, now time.Time) (*roomState, error) {
	def, ok := s.content.Segment(st.SID)
	if !ok {
		def, _ = s.content.Segment(1)
	}
	var count int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM groupfight_rooms
		WHERE cycle = ? AND segment = ? AND settled = 0`, st.Cycle, st.SID).Scan(&count); err != nil {
		return nil, fmt.Errorf("groupfight: counting segment rooms: %w", err)
	}
	room := &roomState{
		Cycle:     st.Cycle,
		Name:      def.RoomNames[count%len(def.RoomNames)],
		SID:       st.SID,
		CreatedAt: now.Unix(),
		UpdatedAt: now.Unix(),
		Members:   []roomMember{},
	}
	result, err := tx.ExecContext(ctx, `INSERT INTO groupfight_rooms (cycle, segment, name, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?)`, room.Cycle, room.SID, room.Name, room.CreatedAt, room.UpdatedAt)
	if err != nil {
		return nil, fmt.Errorf("groupfight: creating room: %w", err)
	}
	room.ID, err = result.LastInsertId()
	return room, err
}

func (s *Service) roomInfo(ctx context.Context, tx *sql.Tx, room *roomState, now time.Time) (map[string]any, error) {
	buffs, err := s.segmentBuffs(ctx, tx, room.SID, now)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"sid":              room.SID,
		"room_id":          room.wireID(),
		"room_name":        room.Name,
		"create_at":        room.CreatedAt,
		"update_at":        room.UpdatedAt,
		"has_first_winner": boolInt(room.WinnerUID != 0),
		"winner_uid":       strconv.FormatInt(room.WinnerUID, 10),
		"is_full":          boolInt(room.IsFull),
		"jiuling": map[string]any{
			"jiulings":     buffs.IDs,
			"expired_time": max(0, buffs.ExpiresAt-now.Unix()),
		},
	}, nil
}

func segmentCounts(ctx context.Context, tx *sql.Tx, key string) (map[int64]int64, error) {
	rows, err := tx.QueryContext(ctx, `SELECT r.segment, COUNT(*) FROM groupfight_members m
		JOIN groupfight_rooms r ON r.id = m.room_id WHERE m.cycle = ? AND r.settled = 0 GROUP BY r.segment`, key)
	if err != nil {
		return nil, fmt.Errorf("groupfight: reading segment counts: %w", err)
	}
	defer rows.Close()
	counts := map[int64]int64{}
	for rows.Next() {
		var sid, count int64
		if err := rows.Scan(&sid, &count); err != nil {
			return nil, fmt.Errorf("groupfight: scanning segment count: %w", err)
		}
		counts[sid] = count
	}
	return counts, rows.Err()
}

func (s *Service) segmentInfo(st *state, counts map[int64]int64) map[string]any {
	var all int64
	for _, count := range counts {
		all += count
	}
	segName := ""
	if def, ok := s.content.Segment(st.SID); ok {
		segName = def.Name
	}
	out := map[string]any{
		"cur": map[string]any{
			"percent":  percentString(counts[st.SID], all),
			"seg_name": segName,
			"seg_num":  st.SID,
		},
		"my_win_percent":   percentString(st.HomeWinTimes, st.HomeFightTimes),
		"max_continue_win": st.MaxContinueWin,
		"next":             []any{},
	}
	if st.SID < s.content.SegmentCount() {
		nextID := st.SID + 1
		nextName := ""
		if def, ok := s.content.Segment(nextID); ok {
			nextName = def.Name
		}
		out["next"] = map[string]any{
			"seg_name": nextName,
			"seg_num":  nextID,
			"percent":  percentString(counts[nextID], all),
		}
	}
	return out
}

func percentString(part, total int64) string {
	if total == 0 {
		return "0%"
	}
	return strconv.FormatFloat(float64(part)/float64(total)*100, 'f', -1, 64) + "%"
}

func countTime(now time.Time) string {
	return sessionCycle(now).End.Format("2006-01-02 15:04:05")
}

func (s *Service) joinPayload(ctx context.Context, tx *sql.Tx, st *state, room *roomState, now time.Time) (map[string]any, error) {
	members := make([]string, 0, len(room.Members))
	for _, member := range room.Members {
		members = append(members, strconv.FormatInt(member.UID, 10))
	}
	info, err := s.roomInfo(ctx, tx, room, now)
	if err != nil {
		return nil, err
	}
	counts, err := segmentCounts(ctx, tx, st.Cycle)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"room":       info,
		"members":    members,
		"user":       st.userPayload(),
		"count_time": countTime(now),
		"seg_info":   s.segmentInfo(st, counts),
	}, nil
}

type boardEntry struct {
	Member roomMember
	Role   *roledata.Role
	State  state
	Score  int64
}

func boardEntries(ctx context.Context, tx *roledata.Transaction, room *roomState) ([]boardEntry, error) {
	entries := make([]boardEntry, 0, len(room.Members))
	for _, member := range room.Members {
		role, err := tx.Load(ctx, member.Identity)
		if errors.Is(err, roledata.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		st, err := loadState(role)
		if err != nil {
			return nil, err
		}
		if st.Cycle != room.Cycle || st.RoomID != room.wireID() {
			continue
		}
		entries = append(entries, boardEntry{
			Member: member,
			Role:   role,
			State:  st,
			Score:  st.Jiuchou*100 + st.Points,
		})
	}
	slices.SortFunc(entries, func(a, b boardEntry) int {
		return cmp.Or(cmp.Compare(b.Score, a.Score), cmp.Compare(a.Member.UID, b.Member.UID))
	})
	return entries, nil
}
