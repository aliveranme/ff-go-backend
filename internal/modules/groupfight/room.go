package groupfight

import (
	"context"
	"sort"
	"strconv"
	"time"
)

// 官方的房间/排行榜/段位集合/奖励缓存都在 Redis, 并且会在结算时整体删除。
// 本模块把这些"对局期"状态放在进程内: 单机部署只有一个战斗服进程, 重启
// 即开新赛季。角色自己的积分/酒筹/连胜仍落在角色档 _groupfight。
type cycle struct {
	Key   string
	Begin time.Time
	End   time.Time
}

// Contains 判断是否处于开战窗口 (按官方意图: 结算后 4 小时再开战, 到结算点)。
func (c cycle) Contains(now time.Time) bool {
	return !now.Before(c.Begin) && now.Before(c.End)
}

// sessionCycle 复现 Reward::getCurrSessionTime 的周期: 两日一结算, 结算点
// 05:00; 结算后 4 小时 (09:00) 开始下一轮。仓库没有 admin 库的
// tbl_reward_session, 因此用固定锚点推出确定性的周期边界。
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
	Account string
	UserID  int64
}

type roomState struct {
	ID             string
	Name           string
	SID            int64
	CreatedAt      int64
	UpdatedAt      int64
	HasFirstWinner bool
	WinnerUID      int64
	IsFull         bool
	Members        []roomMember
}

type segmentBuff struct {
	IDs       []string
	ExpiresAt int64
}

type cachedReward struct {
	EquipID   string
	ExpiresAt int64
}

// segmentBuffsLocked 复现 Jiuling::getRoomBuff: 每个段位随机取 randNum 个
// 酒令, 6 小时刷新一次。随机源可注入, 默认内容下甲子段会全部取到。
func (s *Service) segmentBuffsLocked(sid int64, now time.Time) []string {
	def, ok := s.content.Segment(sid)
	if !ok {
		return nil
	}
	cached := s.segBuffs[sid]
	if cached == nil || cached.ExpiresAt <= now.Unix() {
		ids := pickBuffs(def.Buffs, def.RandNum, s.random)
		cached = &segmentBuff{IDs: ids, ExpiresAt: now.Unix() + int64(6*3600)}
		s.segBuffs[sid] = cached
	}
	out := make([]string, len(cached.IDs))
	copy(out, cached.IDs)
	return out
}

func pickBuffs(source []string, count int, random func(int) int) []string {
	if count <= 0 || len(source) == 0 {
		return nil
	}
	if count > len(source) {
		count = len(source)
	}
	pool := make([]string, len(source))
	copy(pool, source)
	for i := range count {
		j := i
		if remaining := len(pool) - i; remaining > 0 {
			j = i + random(remaining)%remaining
		}
		pool[i], pool[j] = pool[j], pool[i]
	}
	out := make([]string, count)
	copy(out, pool[:count])
	return out
}

func buffsContain(ids []string, want string) bool {
	for _, id := range ids {
		if id == want {
			return true
		}
	}
	return false
}

// joinRoomLocked 复现 Fight::join + Room::addUser: 已有房间直接返回;
// 否则加入当前段位的临时房间, 满 7 人后封房并开新房间。
func (s *Service) joinRoomLocked(st *state, account string, now time.Time) *roomState {
	if st.RoomID != "" && st.RoomID != "0" {
		if room, ok := s.rooms[st.RoomID]; ok && room.SID == st.SID {
			return room
		}
	}

	// 跨周期惰性重置会把 room_id 清回 "0", 但旧房间可能还在进程里
	// (例如结算 cron 尚未执行)。先把该角色从旧房间摘掉, 避免重复占位。
	s.removeMemberLocked(account, memberID(st), now)

	current := s.current[st.SID]
	room := s.rooms[current]
	if room == nil {
		room = s.createRoomLocked(st.SID, now)
	}

	uid := memberID(st)
	for _, member := range room.Members {
		if member.UserID == uid && member.Account == account {
			st.RoomID = room.ID
			return room
		}
	}
	room.Members = append(room.Members, roomMember{Account: account, UserID: uid})
	st.RoomID = room.ID
	room.UpdatedAt = now.Unix()
	if len(room.Members) >= groupSize {
		room.IsFull = true
		delete(s.current, st.SID)
	}
	return room
}

func (s *Service) removeMemberLocked(account string, uid int64, now time.Time) {
	for id, room := range s.rooms {
		if room == nil {
			continue
		}
		kept := room.Members[:0]
		removed := false
		for _, member := range room.Members {
			if member.Account == account && member.UserID == uid {
				removed = true
				continue
			}
			kept = append(kept, member)
		}
		if !removed {
			continue
		}
		room.Members = kept
		room.UpdatedAt = now.Unix()
		if len(room.Members) == 0 {
			delete(s.rooms, id)
			if s.current[room.SID] == id {
				delete(s.current, room.SID)
			}
		}
	}
}

func memberID(st *state) int64 {
	id, _ := strconv.ParseInt(st.UID, 10, 64)
	return id
}

func (s *Service) createRoomLocked(sid int64, now time.Time) *roomState {
	def, ok := s.content.Segment(sid)
	if !ok {
		def, _ = s.content.Segment(1)
	}
	names := def.RoomNames
	total := s.roomCount[sid]
	var name string
	if total >= int64(len(names)) {
		name = names[total%int64(len(names))]
	} else {
		name = names[total]
	}
	s.roomSeq++
	id := "room" + now.Format("060102") + strconv.FormatInt(s.roomSeq, 10)
	room := &roomState{
		ID:        id,
		Name:      name,
		SID:       sid,
		CreatedAt: now.Unix(),
		UpdatedAt: now.Unix(),
	}
	s.rooms[id] = room
	s.roomCount[sid] = total + 1
	s.current[sid] = id
	return room
}

func (s *Service) roomInfoLocked(room *roomState, now time.Time) map[string]any {
	if room == nil {
		return map[string]any{}
	}
	buffs := s.segmentBuffsLocked(room.SID, now)
	remaining := int64(0)
	if cached := s.segBuffs[room.SID]; cached != nil {
		remaining = cached.ExpiresAt - now.Unix()
		if remaining < 0 {
			remaining = 0
		}
	}
	winner := "0"
	if room.HasFirstWinner {
		winner = strconv.FormatInt(room.WinnerUID, 10)
	}
	return map[string]any{
		"sid":              room.SID,
		"room_id":          room.ID,
		"room_name":        room.Name,
		"create_at":        room.CreatedAt,
		"update_at":        room.UpdatedAt,
		"has_first_winner": boolInt(room.HasFirstWinner),
		"winner_uid":       winner,
		"is_full":          boolInt(room.IsFull),
		"jiuling": map[string]any{
			"jiulings":     buffs,
			"expired_time": remaining,
		},
	}
}

// segmentCountsLocked 统计各段位参赛人数; 参赛者都在某个房间里, 与官方
// Segment 集合在结算前的成员等价。
func (s *Service) segmentCountsLocked() map[int64]int64 {
	counts := make(map[int64]int64, len(s.rooms))
	for _, room := range s.rooms {
		counts[room.SID] += int64(len(room.Members))
	}
	return counts
}

func (s *Service) segmentInfoLocked(st *state) map[string]any {
	counts := s.segmentCountsLocked()
	var all int64
	for _, count := range counts {
		all += count
	}
	cur := counts[st.SID]
	segName := ""
	if def, ok := s.content.Segment(st.SID); ok {
		segName = def.Name
	}
	out := map[string]any{
		"cur": map[string]any{
			"percent":  percentString(cur, all),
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

// joinPayload 复现 Fight::getRoomData。
func (s *Service) joinPayloadLocked(st *state, room *roomState, now time.Time) map[string]any {
	members := []string{}
	if room != nil {
		for _, member := range room.Members {
			members = append(members, strconv.FormatInt(member.UserID, 10))
		}
	}
	return map[string]any{
		"room":       s.roomInfoLocked(room, now),
		"members":    members,
		"user":       st.userPayload(),
		"count_time": sessionCycle(now).End.Format("2006-01-02 15:04:05"),
		"seg_info":   s.segmentInfoLocked(st),
	}
}

type boardEntry struct {
	Member roomMember
	Score  int64
}

func (s *Service) boardEntriesLocked(ctx context.Context, room *roomState) []boardEntry {
	if room == nil {
		return nil
	}
	entries := make([]boardEntry, 0, len(room.Members))
	for _, member := range room.Members {
		st := defaultState()
		if _, loaded, err := s.loadRawState(ctx, member.Account, member.UserID); err == nil {
			st = loaded
		}
		entries = append(entries, boardEntry{
			Member: member,
			// 官方 getUserScore(jiuchou, wins, points) 里的 wins 字段并未写入,
			// 因此实际只有 jiuchou*100 + points。
			Score: st.Jiuchou*100 + st.Points,
		})
	}
	sort.SliceStable(entries, func(i, j int) bool {
		if entries[i].Score != entries[j].Score {
			return entries[i].Score > entries[j].Score
		}
		return entries[i].Member.UserID < entries[j].Member.UserID
	})
	return entries
}

func (s *Service) rankLocked(ctx context.Context, room *roomState, uid int64) int64 {
	if room == nil {
		return 0
	}
	for index, entry := range s.boardEntriesLocked(ctx, room) {
		if entry.Member.UserID == uid {
			return int64(index + 1)
		}
	}
	return 0
}

func (s *Service) roomHasMember(room *roomState, account string, uid int64) bool {
	if room == nil {
		return false
	}
	for _, member := range room.Members {
		if member.UserID == uid && member.Account == account {
			return true
		}
	}
	return false
}

func (s *Service) roomOfLocked(roomID string) *roomState {
	if roomID == "" || roomID == "0" {
		return nil
	}
	return s.rooms[roomID]
}

// rewardCacheLocked 复现 Reward::setSegRewardByType: 每个段位每种奖励
// 缓存一件装备, 6 小时过期。随机源可注入。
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
		cached = &cachedReward{EquipID: equip, ExpiresAt: now.Unix() + int64(s.content.refreshExpire/time.Second)}
		s.segRewards[sid][kind] = cached
	}
	ttl := cached.ExpiresAt - now.Unix()
	if ttl < 0 {
		ttl = 0
	}
	return cached.EquipID, ttl
}
